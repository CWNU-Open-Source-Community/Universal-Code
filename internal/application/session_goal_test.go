package application_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestThreadSessionGoalContinuesSameInputUntilCompleted(t *testing.T) {
	path := filepath.Join(t.TempDir(), "goal.db")
	st := openHistoryRecallStore(t, path)
	_, run := createHistoryRecallRun(t, st, "track-goal", "")
	provider := newGeneratedProtocolProvider()
	const objective = "Inspect both project entry points"
	var n int
	var originalTurn string
	provider.normal = func(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
		n++
		switch n {
		case 1:
			originalTurn = req.Metadata["turn"]
			if !hasToolSpec(req, "session_goal") {
				t.Fatal("root model did not receive session_goal")
			}
			return toolResponse("create-goal", "session_goal", `{"action":"create","objective":"Inspect both project entry points","expected_version":0}`), nil
		case 2:
			if receipt := lastBoardReceipt(t, req); !strings.Contains(receipt.Stdout, `"version":1`) {
				t.Fatalf("create = %+v", receipt)
			}
			return historyRecallFinish(), nil
		case 3:
			if originalTurn == req.Metadata["turn"] || !strings.Contains(generatedRequestText(req), objective) {
				t.Fatal("active goal did not enter a subsequent model turn")
			}
			return toolResponse("stale-goal", "session_goal", `{"action":"update","expected_version":2,"status":"completed"}`), nil
		case 4:
			if receipt := lastBoardReceipt(t, req); receipt.Code != string(apperror.CodeConflict) {
				t.Fatalf("stale goal = %+v", receipt)
			}
			return toolResponse("finish-goal", "session_goal", `{"action":"update","expected_version":1,"objective":"Inspect both reviewed entry points","status":"completed","progress":"Both paths verified"}`), nil
		case 5:
			if receipt := lastBoardReceipt(t, req); !strings.Contains(receipt.Stdout, `"status":"completed"`) {
				t.Fatalf("update = %+v", receipt)
			}
			return historyRecallFinish(), nil
		}
		t.Fatal("completed goal caused another turn")
		return nil, nil
	}
	turns, _ := generatedThreadServices(st, provider, nil)
	submitHistoryRecall(t, turns, run.ID, "goal-test-operator", "Track this goal and keep working until both entries are inspected.")
	if n != 5 {
		t.Fatalf("expected goal continuation and completion, got %d model calls", n)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st = openHistoryRecallStore(t, path)
	defer st.Close()
	goal, err := st.GetSessionGoal(t.Context(), run.ID)
	if err != nil || goal == nil || goal.Status != "completed" || goal.Version != 2 || goal.Progress != "Both paths verified" || goal.Objective != "Inspect both reviewed entry points" {
		t.Fatalf("reopened goal = %+v, %v", goal, err)
	}
	reopened := newGeneratedProtocolProvider()
	reads := 0
	reopened.normal = func(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
		reads++
		if reads == 1 {
			return toolResponse("read-goal", "session_goal", `{"action":"get"}`), nil
		}
		if receipt := lastBoardReceipt(t, req); reads != 2 || !strings.Contains(receipt.Stdout, goal.Progress) {
			t.Fatalf("read after restart = %+v", receipt)
		}
		return historyRecallFinish(), nil
	}
	turns, _ = generatedThreadServices(st, reopened, nil)
	submitHistoryRecall(t, turns, run.ID, "goal-read-after-restart", "Read back my tracked goal and its last progress.")
	if reads != 2 {
		t.Fatalf("read after restart used %d model calls", reads)
	}
	_, other := createHistoryRecallRun(t, st, "unrelated-chat", "")
	if visible, err := st.GetSessionGoal(t.Context(), other.ID); err != nil || visible != nil {
		t.Fatalf("goal crossed chats: %+v %v", visible, err)
	}
}

func TestSessionGoalRespectsWaitAndRunTurnBudget(t *testing.T) {
	for _, tc := range []struct {
		name      string
		maxTurns  int
		toolLimit int64
		wait      bool
	}{{"wait", 10, 10, true}, {"last_turn", 1, 10, false}, {"last_tool", 10, 1, false}} {
		t.Run(tc.name, func(t *testing.T) {
			st := openHistoryRecallStore(t, filepath.Join(t.TempDir(), "goal-boundary.db"))
			defer st.Close()
			_, seed := createHistoryRecallRun(t, st, "goal-boundary", "")
			mission, err := st.GetMission(t.Context(), seed.MissionID)
			if err != nil {
				t.Fatal(err)
			}
			_, run, err := application.NewRunService(st).Create(t.Context(), application.CreateRunRequest{Goal: "Track release checks", Profile: "code", Surface: "code", Phase: "deliver", WorkspaceID: mission.WorkspaceID, ModelRoute: "tool-loop/model", Interactive: true, Budget: domain.Budget{MaxTurns: tc.maxTurns, MaxToolCalls: tc.toolLimit}})
			if err != nil {
				t.Fatal(err)
			}
			p := newGeneratedProtocolProvider()
			n := 0
			p.normal = func(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
				n++
				switch n {
				case 1:
					return toolResponse("new-goal", "session_goal", `{"action":"create","objective":"Check the accepted release","expected_version":0}`), nil
				case 2:
					if tc.wait {
						return textResponse(rootActionResponse(domain.RootActionWait, "Need the release identifier", "", "Awaiting release identifier")), nil
					}
					return historyRecallFinish(), nil
				}
				t.Fatal("active goal overrode the wait or turn budget")
				return nil, nil
			}
			turns, _ := generatedThreadServices(st, p, nil)
			res, runErr := turns.Execute(t.Context(), application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: domain.InitialThreadID(run.ID), Content: "Track the release goal until the release has been checked.", OperationKey: "goal-boundary-" + tc.name, RequestedBy: "test_operator"})
			if tc.wait {
				assertHistoryRecallSettled(t, res, runErr)
			} else if runErr == nil || res.Execution == nil || res.Execution.Handoff.Result == nil || res.Execution.Handoff.Result.ErrorCode != "resource_exhausted" {
				t.Fatalf("goal budget must be visibly exhausted, not successfully finished: result=%+v err=%v", res.Execution, runErr)
			}
			goal, err := st.GetSessionGoal(t.Context(), run.ID)
			if err != nil || n != 2 || goal == nil || goal.Status != "active" {
				t.Fatalf("goal = %+v, calls=%d, %v", goal, n, err)
			}
		})
	}
}

func TestInterruptStopsActiveSessionGoalContinuation(t *testing.T) {
	st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 6, MaxToolCalls: 6})
	input.Content = "Track my goal to inspect both entry points."
	started := make(chan struct{})
	provider := &boundaryJourneyProvider{}
	provider.respond = func(ctx context.Context, req llm.ChatRequest, index int) (*llm.ChatResponse, error) {
		switch index {
		case 1:
			return toolResponse("make-goal", "session_goal", `{"action":"create","objective":"Inspect both entry points","expected_version":0}`), nil
		case 2:
			return historyRecallFinish(), nil
		case 3:
			close(started)
			<-ctx.Done()
			return nil, ctx.Err()
		default:
			return nil, errors.New("unexpected dispatch after interrupt")
		}
	}
	turns := toolBoundaryService(st, st, provider)
	done := make(chan error, 1)
	go func() { _, err := turns.Execute(t.Context(), input); done <- err }()
	select {
	case <-started:
	case <-time.After(15 * time.Second):
		t.Fatal("goal continuation did not start")
	}
	state, err := turns.ExecutionState(t.Context(), input.ThreadID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := turns.Interrupt(t.Context(), input.ThreadID, state.ExecutionID); err != nil {
		t.Fatal(err)
	}
	if err := awaitTurnResult(t, done); apperror.CodeOf(err) != apperror.CodeCancelled {
		t.Fatalf("interrupt = %v", err)
	}
	checkpoint, _, err := st.GetSupervisorCheckpoint(t.Context(), run.ID)
	if err != nil || checkpoint.Phase != domain.SupervisorIdle || len(provider.Requests()) != 3 {
		t.Fatalf("after interrupt checkpoint=%+v err=%v calls=%d", checkpoint, err, len(provider.Requests()))
	}
	msgs, err := st.ListSessionMessages(t.Context(), run.SessionID, true)
	if err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, message := range msgs {
		if message.Role == "user" && message.Content == input.Content {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("accepted input was stored %d times", count)
	}
}

func TestWorkspaceFreeCodeChatUpdatesItsGoalAndWorkItem(t *testing.T) {
	st := openHistoryRecallStore(t, filepath.Join(t.TempDir(), "chat.db"))
	defer st.Close()
	_, run, err := application.NewRunService(st).Create(t.Context(), application.CreateRunRequest{
		Goal: "Check the release brief", Profile: "code", Surface: "code", Phase: "deliver", ModelRoute: "tool-loop/model",
		Interactive: true, Budget: domain.Budget{MaxTurns: 6, MaxToolCalls: 8},
	})
	if err != nil {
		t.Fatal(err)
	}
	root, found, err := st.GetRootAgent(t.Context(), run.ID)
	if err != nil || !found {
		t.Fatalf("root = %v, %v", found, err)
	}
	board := application.NewWorkItemService(st)
	item, err := board.Create(t.Context(), application.CreateWorkItemRequest{RunID: run.ID, OwnerAgentID: root.ID, Title: "Check release notes"})
	if err != nil {
		t.Fatal(err)
	}
	provider := newGeneratedProtocolProvider()
	calls := 0
	provider.normal = func(_ context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
		calls++
		switch calls {
		case 1:
			return toolResponse("goal", "session_goal", `{"action":"create","objective":"Check the release brief","expected_version":0}`), nil
		case 2:
			if got := lastBoardReceipt(t, req); !strings.Contains(got.Stdout, `"status":"active"`) {
				t.Fatalf("goal = %+v", got)
			}
			return toolResponse("list", "work_item_list", `{}`), nil
		case 3:
			if got := lastBoardReceipt(t, req); !strings.Contains(got.Stdout, item.ID) {
				t.Fatalf("list = %+v", got)
			}
			return toolResponse("start", "work_item_transition", fmt.Sprintf(`{"work_item_id":%q,"expected_version":1,"status":"in_progress"}`, item.ID)), nil
		case 4:
			if got := lastBoardReceipt(t, req); !strings.Contains(got.Stdout, `"version":2`) {
				t.Fatalf("item = %+v", got)
			}
			return toolResponse("pause", "session_goal", `{"action":"update","expected_version":1,"status":"paused"}`), nil
		case 5:
			if got := lastBoardReceipt(t, req); !strings.Contains(got.Stdout, `"status":"paused"`) {
				t.Fatalf("paused goal = %+v", got)
			}
			return historyRecallFinish(), nil
		default:
			t.Fatal("paused goal continued")
		}
		return nil, nil
	}
	turns, _ := generatedThreadServices(st, provider, nil)
	submitHistoryRecall(t, turns, run.ID, "workspace-free-board", "Track the brief, start my assigned item and pause the goal.")
	if calls != 5 {
		t.Fatalf("unexpected model calls: %d", calls)
	}
}
