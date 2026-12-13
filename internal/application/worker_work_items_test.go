package application

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
)

func TestWorkerWorkItemToolsUseAssignedBoardAndRecordedCall(t *testing.T) {
	ctx := t.Context()
	st, run, root, lease, caps := newCommandRuntimeTestRuntime(t, ctx)
	worker := newWorkerCommandTestActor(t, st, &CommandRuntimeService{}, run, root, lease, &domain.WorkerProfile{Tools: []string{"work_item_list", "work_item_transition"}})
	s := NewAgentRunner(st, nil, policy.NewDefaultChecker()).WithExecutionPermissionCapabilities(caps)
	catalogue, err := s.workerToolCatalogue(ctx, worker.ref)
	if err != nil || len(catalogue.specs()) != 2 {
		t.Fatalf("worker tools = %+v, %v", catalogue.specs(), err)
	}
	childOnly := newWorkerCommandTestActor(t, st, &CommandRuntimeService{}, run, root, lease, &domain.WorkerProfile{Tools: []string{"work_item_list"}})
	readOnly, err := s.workerToolCatalogue(ctx, childOnly.ref)
	if err != nil || len(readOnly.specs()) != 1 || readOnly.specs()[0].Name != "work_item_list" {
		t.Fatalf("narrowed worker = %+v,%v", readOnly.specs(), err)
	}
	board := NewWorkItemService(st)
	create := func(title, owner string) domain.WorkItem {
		item, err := board.Create(ctx, CreateWorkItemRequest{RunID: run.ID, Title: title, OwnerAgentID: owner})
		if err != nil {
			t.Fatal(err)
		}
		return item
	}
	own, other := create("Check my assigned source", worker.child.ID), create("Private sibling item", childOnly.child.ID)
	model := llm.ModelAttempt{Number: 1, TransportAttempt: 1, MaxAttempts: 1, Provider: "worker-board", Model: "fixture"}
	if _, err := st.RecordSpecialistModelStarted(ctx, worker.ref, model); err != nil {
		t.Fatal(err)
	}
	if _, err := st.RecordSpecialistModelStarted(ctx, childOnly.ref, model); err != nil {
		t.Fatal(err)
	}
	model.Elapsed, model.Outcome = time.Millisecond, llm.OutcomeSuccess
	change := func(item domain.WorkItem) json.RawMessage {
		return json.RawMessage(fmt.Sprintf(`{"work_item_id":%q,"expected_version":1,"status":"blocked","reason":"waiting for the acceptance check"}`, item.ID))
	}
	decision := policy.Decision{Allowed: true, Risk: "low", Reason: "record child tool calls"}
	usage := llm.Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}
	_, err = st.RecordSpecialistToolModelCompleted(ctx, childOnly.ref, model, llm.ChatResponse{
		Usage: usage, ToolCalls: []llm.ToolCall{{ID: "not-delegated", Name: "work_item_transition", Arguments: change(other)}},
	}, "execute the authenticated worker brief", decision)
	if apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("list-only worker submitted a status change: %v", err)
	}
	calls := []llm.ToolCall{
		{ID: "my-work", Name: "work_item_list", Arguments: json.RawMessage("{}")},
		{ID: "block-own", Name: "work_item_transition", Arguments: change(own)},
		{ID: "try-sibling", Name: "work_item_transition", Arguments: change(other)},
	}
	_, err = st.RecordSpecialistToolModelCompleted(ctx, worker.ref, model, llm.ChatResponse{Usage: usage, ToolCalls: calls},
		"execute the authenticated worker brief", decision)
	if err != nil {
		t.Fatal(err)
	}
	attempt, _, err := st.GetAgentAttempt(ctx, worker.ref.AttemptID)
	if err != nil {
		t.Fatal(err)
	}
	mission, err := st.GetMission(ctx, run.MissionID)
	if err != nil {
		t.Fatal(err)
	}
	for _, native := range calls {
		authority := catalogue.tools[native.Name].authority
		stored, err := st.BindSpecialistToolAuthority(ctx, worker.ref, native.ID, string(authority))
		if err != nil {
			t.Fatal(err)
		}
		call, err := workerGatewayCall(stored, run, mission, worker.child, attempt)
		if err != nil {
			t.Fatal(err)
		}
		out, err := s.tools.Invoke(ctx, call)
		switch native.ID {
		case "my-work":
			if err != nil || out.Result == nil || !strings.Contains(out.Result.Stdout, own.ID) || strings.Contains(out.Result.Stdout, other.ID) {
				t.Fatalf("list = %+v,%v", out.Result, err)
			}
		case "block-own":
			if err != nil || out.Result == nil || !strings.Contains(out.Result.Stdout, `"version":2`) {
				t.Fatalf("transition = %+v,%v", out.Result, err)
			}
			call.InvocationID = out.Call.InvocationID
			replayed, err := (workItemTools{st, caps}).ExecuteWorkItemTool(ctx, call)
			if err != nil || string(replayed) != out.Result.Stdout {
				t.Fatalf("replay = %s,%v", replayed, err)
			}
			call.SessionID = run.SessionID
			if _, err := (workItemTools{st, caps}).ExecuteWorkItemTool(ctx, call); err == nil {
				t.Fatal("parent session accepted for child mutation")
			}
		case "try-sibling":
			if apperror.CodeOf(err) != apperror.CodeNotFound {
				t.Fatalf("sibling update = %v", err)
			}
		}
	}
	stored, err := board.Get(ctx, own.ID)
	if err != nil || stored.Status != domain.WorkItemBlocked || stored.Version != 2 {
		t.Fatalf("stored item = %+v,%v", stored, err)
	}
	stored, err = board.Get(ctx, other.ID)
	if err != nil || stored.Status != domain.WorkItemPending || stored.Version != 1 {
		t.Fatalf("sibling item = %+v,%v", stored, err)
	}
}
