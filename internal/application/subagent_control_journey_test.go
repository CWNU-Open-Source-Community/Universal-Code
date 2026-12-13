package application_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func TestCodeThreadForkSendWaitAndReceiveChildReport(t *testing.T) {
	ctx := t.Context()
	st, run, _, request := toolBoundaryFixture(t, domain.Budget{MaxTurns: 20, MaxToolCalls: 32})
	const proposal = `{"version":"child_task_proposal.v1","tasks":[{"title":"Review names","goal":"Review the names in the task brief","skills":["model.chat"],"worker":{"history_scope":"fork_completed_turns","tools":[]},"turn_limit":4,"token_limit":4000,"timeout_millis":30000}]}`
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		toolResponse("propose-fork", "child_task_propose", proposal),
		textResponse(rootActionResponse(domain.RootActionFinish, "Prepared the names review.", "Proposal recorded", "")),
	}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithGeneratedContextCompaction(false)
	turns := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st), execution)
	request.Content = "The approved glossary uses marigold. Propose a worker to review the names."
	if _, err := turns.Execute(ctx, request); err != nil {
		t.Fatal(err)
	}
	proposals, err := st.ListChildTaskProposals(ctx, run.ID, 10)
	if err != nil || len(proposals) != 1 {
		t.Fatalf("proposals=%+v err=%v", proposals, err)
	}
	control := application.NewChildTaskControlService(st)
	id := proposals[0].ID
	if _, _, err := control.AdmitChildTaskProposal(ctx, run.ID, id, "unapproved-fork-operation"); err == nil {
		t.Fatal("fork bypassed proposal review")
	}
	if _, _, err := control.ReviewChildTaskProposal(ctx, run.ID, domain.ChildTaskReview{ProposalID: id, Action: "approve", Reviewer: "operator", FanoutTier: "1", ReviewedAt: time.Now()}, "approve-fork-operation"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.SaveSessionMessage(ctx, session.NewMessage(run.SessionID, "user", "uncommitted parent marker")); err != nil {
		t.Fatal(err)
	}
	_, assignments, err := control.AdmitChildTaskProposal(ctx, run.ID, id, "admit-fork-operation")
	if err != nil || len(assignments) != 1 || assignments[0].AdmittedAgentID == "" {
		t.Fatalf("admit=%+v err=%v", assignments, err)
	}
	child := assignments[0].AdmittedAgentID
	assertOtherRunCannotReachChild(t, st, run, child)
	root, _, err := st.GetRootAgent(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	subagentCall := func(callID, action, target, instruction string) *llm.ChatResponse {
		args := map[string]string{"action": action}
		if target != "" {
			args["agent_id"] = target
		}
		if instruction != "" {
			args["instruction"] = instruction
		}
		raw, _ := json.Marshal(args)
		return toolResponse(callID, "subagent_control", string(raw))
	}
	const extra = "Check the plural spelling too."
	provider.responses = append(provider.responses, subagentCall("list", "list", "", ""), subagentCall("read-root", "status", root.ID, ""),
		subagentCall("send", "send", child, extra), subagentCall("send-retry", "send", child, extra), subagentCall("wait", "wait", child, ""),
		textResponse(rootActionResponse(domain.RootActionWait, "Waiting for the names review.", "", "child review pending")))
	request.OperationKey = "wait-for-names-review"
	request.Content = "Private late parent marker. Send the additional instruction and wait for the approved worker."
	if _, err := turns.Execute(ctx, request); err != nil {
		t.Fatal(err)
	}
	cp, _, err := st.GetSupervisorCheckpoint(ctx, run.ID)
	state, runErr := st.GetRun(ctx, run.ID)
	if err != nil || runErr != nil || cp.Phase != domain.SupervisorWaiting || state.Status != domain.RunRunning {
		t.Fatalf("parent did not park: checkpoint=%+v run=%s err=%v/%v", cp, state.Status, err, runErr)
	}
	inbox, err := st.ListAgentMessages(ctx, child, true, 10)
	if err != nil || len(inbox) != 2 {
		t.Fatalf("inbox=%+v err=%v", inbox, err)
	}
	const outcome = "Spelling verified using the approved glossary."
	report := domain.CompletionReport{Version: domain.CompletionReportVersion, Outcome: domain.CompletionSucceeded, Summary: outcome, WorkItemIDs: []string{}, NoteIDs: []string{}}
	before := len(provider.Requests())
	provider.responses = append(provider.responses,
		textResponse(specialistResponse(t, domain.SpecialistAction{Version: domain.SpecialistLifecycleVersion, Kind: domain.SpecialistActionFinish, Message: outcome, Report: &report})),
		subagentCall("finished-status", "status", child, ""), subagentCall("finished-wait", "wait", child, ""), subagentCall("late-send", "send", child, "A new terminal instruction"),
		textResponse(rootActionResponse(domain.RootActionFinish, "Received the glossary review.", "Verified", "")))
	service := application.NewSpecialistExecutionService(st, router, policy.NewDefaultChecker()).WithExecutionRuntime(execution).WithCompletionSummary(execution)
	continuation := application.ContinueSpecialistRequest{RunID: run.ID, AgentID: child, OperationKey: "execute-approved-names-review"}
	result, err := service.ContinueSpecialist(ctx, continuation)
	if err != nil || result.SummaryStatus != "completed" {
		t.Fatalf("continuation=%+v err=%v", result, err)
	}
	requests := provider.Requests()
	messages := func(index int) string {
		if index >= len(requests) {
			t.Fatalf("missing model request %d (total %d)", index, len(requests))
		}
		raw, _ := json.Marshal(requests[index].Messages)
		return string(raw)
	}
	childPrompt := messages(before)
	for _, marker := range []string{"marigold", "Prepared the names review.", extra} {
		if !strings.Contains(childPrompt, marker) {
			t.Fatalf("child did not receive %q", marker)
		}
	}
	for _, marker := range []string{"Private late parent marker", "uncommitted parent marker"} {
		if strings.Contains(childPrompt, marker) {
			t.Fatalf("fork included %q", marker)
		}
	}
	if !strings.Contains(messages(3), child) || !strings.Contains(messages(4), "no admitted direct child") || !strings.Contains(messages(before+1), outcome) ||
		!strings.Contains(messages(before+2), outcome) || len(requests[before+3].Tools) == 0 || !strings.Contains(messages(before+4), "terminal agent") {
		t.Fatal("parent did not observe the scoped discovery, denial, completion or immediate terminal wait")
	}
	inbox, err = st.ListAgentMessages(ctx, child, false, 10)
	if err != nil || len(inbox) != 2 || inbox[1].Status != domain.AgentMessageConsumed {
		t.Fatalf("settled inbox=%+v err=%v", inbox, err)
	}
	final, err := st.ListSessionMessages(ctx, run.SessionID, false)
	if err != nil || len(final) == 0 || final[len(final)-1].Content != "Received the glossary review." {
		t.Fatalf("parent summary unavailable: %v", err)
	}
	retry, err := service.ContinueSpecialist(ctx, continuation)
	if err != nil || !retry.Replayed || len(provider.Requests()) != len(requests) {
		t.Fatalf("replay=%+v err=%v", retry, err)
	}
}

func assertOtherRunCannotReachChild(t *testing.T, st *store.SQLiteStore, owner domain.Run, childID string) {
	t.Helper()
	ctx := t.Context()
	mission, err := st.GetMission(ctx, owner.MissionID)
	if err != nil {
		t.Fatal(err)
	}
	_, other, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "Inspect my admitted children", Profile: "code", Surface: "code", Phase: "deliver",
		WorkspaceID: mission.WorkspaceID, ModelRoute: "tool-loop/model", Interactive: true, Budget: domain.Budget{MaxTurns: 8, MaxToolCalls: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := &scriptedToolProvider{}
	for _, action := range []string{"list", "status", "send", "wait"} {
		args := map[string]string{"action": action}
		if action != "list" {
			args["agent_id"] = childID
		}
		if action == "send" {
			args["instruction"] = "Foreign instruction"
		}
		payload, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		provider.responses = append(provider.responses, toolResponse("other-"+action, "subagent_control", string(payload)))
	}
	provider.responses = append(provider.responses, textResponse(rootActionResponse(domain.RootActionFinish, "No child accessible.", "No assigned child", "")))
	turns := toolBoundaryService(st, st, provider)
	_, err = turns.Execute(ctx, application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: domain.InitialThreadID(other.ID), Content: "Inspect child visibility in this chat.", OperationKey: "foreign-child-visibility", RequestedBy: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, other.ID, 0, 10)
	if err != nil || len(rounds) != 4 {
		t.Fatalf("other Run calls=%d err=%v", len(rounds), err)
	}
	for _, round := range rounds {
		c := round.Calls[0]
		var input struct {
			Action string `json:"action"`
		}
		if err := json.Unmarshal([]byte(c.PayloadJSON), &input); err != nil {
			t.Fatal(err)
		}
		if input.Action == "list" {
			if c.Status != domain.SupervisorToolCompleted || strings.Contains(c.ResultJSON, childID) {
				t.Fatalf("foreign child listed: %s", c.ResultJSON)
			}
		} else if c.Status != domain.SupervisorToolFailed || !strings.Contains(c.ResultJSON, "no admitted direct child") {
			t.Fatalf("foreign call %s was not scoped: %s", c.CallID, c.ResultJSON)
		}
	}
	inbox, err := st.ListAgentMessages(ctx, childID, true, 10)
	if err != nil || len(inbox) != 1 || strings.Contains(inbox[0].PayloadJSON, "Foreign instruction") {
		t.Fatalf("foreign send changed inbox: %+v err=%v", inbox, err)
	}
}
