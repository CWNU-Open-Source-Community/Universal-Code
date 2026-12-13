package application_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/threadtranscript"
)

func explainChatJourneyFailure(t *testing.T, st *store.SQLiteStore, run domain.Run, provider *scriptedToolProvider) {
	t.Helper()
	t.Cleanup(func() {
		if !t.Failed() {
			return
		}
		events, _ := st.ListRunEvents(context.Background(), run.ID)
		for _, e := range events {
			if strings.Contains(e.Type, "fail") || strings.Contains(e.Type, "result") || strings.Contains(e.Type, "reject") || strings.Contains(e.Type, "retry") {
				t.Log(e.Type, e.PayloadJSON)
			}
		}
		if requests := provider.Requests(); len(requests) > 0 {
			var names []string
			for _, tool := range requests[0].Tools {
				names = append(names, tool.Name)
			}
			t.Log("requests", len(requests), "offered", names)
		}
	})
}

func TestPresentProjectsExistingFilesIntoOriginalChat(t *testing.T) {
	const name = "budget 50% #1.pdf"
	st, run, provider, turns := newThreadPlanFixture(t,
		toolResponse("report", "present", `{"paths":["budget 50% #1.pdf","notes.txt"]}`),
		textResponse(rootActionResponse(domain.RootActionWait, "交付完成。", "", "await review")))
	explainChatJourneyFailure(t, st, run, provider)
	ws, err := st.GetWorkspaceByID(t.Context(), "workspace-thread-plan")
	if err != nil {
		t.Fatal(err)
	}
	for path, data := range map[string][]byte{name: {37, 80, 68, 70, 45, 0, 255}, "notes.txt": []byte("Existing project note")} {
		if err := os.WriteFile(filepath.Join(ws.RootPath, path), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	sendThreadPlanInput(t, turns, run, "deliver-existing", "Deliver the existing budget and notes.")
	reqs := provider.Requests()
	if len(reqs) != 2 || !slices.ContainsFunc(reqs[0].Tools, func(s llm.ToolSpec) bool { return s.Name == "present" }) {
		t.Fatalf("present not called through normal tool selection: %d requests", len(reqs))
	}
	thread := domain.InitialThreadID(run.ID)
	source, err := st.ListThreadTranscriptSourceBefore(t.Context(), thread, 0, 0, threadtranscript.MaxSourceRecords)
	if err != nil {
		t.Fatal(err)
	}
	items, err := threadtranscript.Build(thread, source)
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, item := range items {
		if len(item.PresentedFiles) == 0 {
			continue
		}
		found++
		if item.RunID != run.ID || item.ToolName != "present" || item.Status != "completed" || !slices.Equal(item.PresentedFiles, []string{name, "notes.txt"}) {
			t.Fatalf("incorrect delivered files: %+v", item)
		}
	}
	if found != 1 {
		t.Fatalf("expected one durable file list, got %d: %+v", found, items)
	}
}

func TestChatScheduledTaskConfirmationAndDueExecution(t *testing.T) {
	ctx := t.Context()
	start := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	prompt := "Count the open documentation tasks in this chat."
	data, err := json.Marshal(map[string]any{"action": "create", "at": start, "prompt": prompt})
	if err != nil {
		t.Fatal(err)
	}
	st, run, provider, turns := newThreadPlanFixture(t,
		toolResponse("schedule-it", "schedule_task", string(data)),
		textResponse(rootActionResponse(domain.RootActionFinish, "Saved in Automations for confirmation.", "scheduled task prepared", "")),
		textResponse(rootActionResponse(domain.RootActionFinish, "No open documentation tasks.", "scheduled task completed", "")))
	explainChatJourneyFailure(t, st, run, provider)
	_, err = turns.ControlPlan(ctx, application.ThreadPlanControlRequest{Version: application.PlanDeliveryControlProtocolVersion, ThreadID: domain.InitialThreadID(run.ID), RunID: run.ID, Action: "enter_deliver", OperationKey: "scheduled-task-deliver", RequestedBy: "operator"})
	if err != nil {
		t.Fatal(err)
	}
	sendThreadPlanInput(t, turns, run, "create-schedule", "Schedule a one-time documentation count in this chat.")
	clock := &scheduledStaticClock{now: start.Add(-time.Second)}
	svc := application.NewScheduledJobService(st).WithClock(clock).WithExecution(turns, nil)
	jobs, err := svc.List(ctx, run.ID, 10)
	if err != nil || len(jobs) != 1 {
		t.Fatalf("chat-created schedule missing: %+v %v", jobs, err)
	}
	job := jobs[0]
	if job.Status != domain.ScheduledJobPaused || job.ExecutionConsentVersion != 0 || job.Spec.ExecutionTarget.Prompt != prompt {
		t.Fatalf("unexpected proposal: %+v", job)
	}
	if processed, err := svc.RunDueConfirmed(ctx, "desktop", start); processed || err != nil {
		t.Fatalf("unconfirmed job ran: %t %v", processed, err)
	}
	request := application.TransitionScheduledJobRequest{Version: domain.ScheduledJobControlProtocolVersion, RunID: run.ID, JobID: job.ID,
		Action: domain.ScheduledJobResume, ExpectedRevision: job.Revision, OperationKey: "confirm-chat-schedule", RequestedBy: "http_control"}
	if _, err := svc.Transition(ctx, request); err == nil {
		t.Fatal("ordinary resume authorized an unconfirmed task")
	}
	request.ExecutionConsentVersion = 1
	confirmed, err := svc.Transition(ctx, request)
	if err != nil || confirmed.Job.ExecutionConsentVersion != 1 || confirmed.Job.NextWakeAt == nil || !confirmed.Job.NextWakeAt.Equal(start) {
		t.Fatalf("confirmation or start time: %+v %v", confirmed, err)
	}
	if retry, err := svc.Transition(ctx, request); err != nil || !retry.Replayed {
		t.Fatalf("confirmation retry: %+v %v", retry, err)
	}
	clock.Set(start)
	processed, err := svc.RunDueConfirmed(ctx, "desktop", start)
	if !processed || err != nil {
		t.Fatalf("due job: %t %v", processed, err)
	}
	snapshot, err := svc.Get(ctx, job.ID, 10, 10)
	if err != nil || snapshot.Job.Status != domain.ScheduledJobCompleted || len(snapshot.Executions) != 1 || snapshot.Executions[0].MessageID == "" {
		t.Fatalf("scheduled receipt: %+v %v", snapshot, err)
	}
	messages, err := st.ListThreadMessagesPage(ctx, domain.InitialThreadID(run.ID), false, 0, 100)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, m := range messages {
		if m.Content == prompt && m.Role == "user" {
			seen++
		}
	}
	if seen != 1 || len(provider.Requests()) != 3 {
		t.Fatalf("scheduled messages=%d model requests=%d", seen, len(provider.Requests()))
	}
}

func TestChatScheduleListEditAndCancel(t *testing.T) {
	ctx := t.Context()
	st, run, provider, turns := newThreadPlanFixture(t)
	explainChatJourneyFailure(t, st, run, provider)
	at := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	var oldID, replacementID string
	provider.respond = func(req llm.ChatRequest, round int) (*llm.ChatResponse, error) {
		call := func(action string, args map[string]any) *llm.ChatResponse {
			args["action"] = action
			raw, err := json.Marshal(args)
			if err != nil {
				t.Fatal(err)
			}
			return toolResponse(action, "schedule_task", string(raw))
		}
		current := func() domain.ScheduledJob {
			jobs, err := st.ListScheduledJobs(ctx, run.ID, 10)
			if err != nil || len(jobs) == 0 {
				t.Fatalf("read saved jobs: %v %v", jobs, err)
			}
			return jobs[0]
		}
		switch round {
		case 0:
			return call("create", map[string]any{"at": at, "prompt": "Check docs", "interval_seconds": 120}), nil
		case 1:
			oldID = current().ID
			return call("list", map[string]any{}), nil
		case 2:
			return call("get", map[string]any{"id": oldID}), nil
		case 3:
			return call("update", map[string]any{"id": oldID, "expected_revision": 1, "interval_seconds": 180, "prompt": "Check changelog", "max_runs": 4}), nil
		case 4:
			edited := current()
			if edited.ID == oldID || edited.Spec.ExecutionTarget.Prompt != "Check changelog" || edited.Spec.Schedule.IntervalSeconds != 180 || edited.Spec.MaxRounds != 4 {
				t.Fatalf("edit did not replace scheduled task: %+v", edited)
			}
			replacementID = edited.ID
			return call("cancel", map[string]any{"id": edited.ID, "expected_revision": edited.Revision}), nil
		default:
			return planWait(), nil
		}
	}
	sendThreadPlanInput(t, turns, run, "manage-schedule", "Create, inspect, change and cancel the documentation schedule.")
	for _, id := range []string{oldID, replacementID} {
		job, err := st.GetScheduledJob(ctx, id)
		if err != nil || job.Status != domain.ScheduledJobCancelled || job.NextWakeAt != nil {
			t.Fatalf("scheduled task still active: %+v %v", job, err)
		}
	}
	for _, round := range []int{2, 3} {
		var sawID bool
		for _, m := range provider.Requests()[round].Messages {
			for _, r := range m.ToolResults {
				if strings.Contains(r.Content, oldID) {
					sawID = true
				}
			}
		}
		if !sawID {
			t.Errorf("model did not receive the task ID after read at round %d", round)
		}
	}
}
