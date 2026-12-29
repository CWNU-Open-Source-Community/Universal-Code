package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/tools"
)

type interruptedReadChecker struct {
	policy.Checker
	calls   atomic.Int32
	started chan struct{}
	release <-chan struct{}
}

func (c *interruptedReadChecker) CheckToolCall(call tools.Call) policy.Decision {
	if strings.HasPrefix(call.Name, "workspace_") {
		c.calls.Add(1)
		select {
		case c.started <- struct{}{}:
			<-c.release
		case <-c.release:
		}
	}
	return c.Checker.CheckToolCall(call)
}

func TestThreadTurnInterruptedWorkspaceRead(t *testing.T) {
	for _, scenario := range []string{"live", "parallel", "historical", "replaced lease", "pending write"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 4, MaxToolCalls: 8})
			input.Content = "Read README.md"
			batch := boundaryRead("in-flight", 1)
			if scenario == "parallel" {
				batch.ToolCalls = append(batch.ToolCalls,
					llm.ToolCall{ID: "list", Name: "workspace_list", Arguments: json.RawMessage(`{"version":"agent-code-tools.v1","path":".","limit":5}`)},
					llm.ToolCall{ID: "glob", Name: "workspace_glob", Arguments: json.RawMessage(`{"version":"agent-code-tools.v1","pattern":"*.md","limit":5}`)},
					llm.ToolCall{ID: "grep", Name: "workspace_grep", Arguments: json.RawMessage(`{"version":"agent-code-tools.v1","query":"original","pattern":"*.md","limit":5}`)},
				)
			}
			reads := len(batch.ToolCalls)
			if scenario == "pending write" {
				batch.ToolCalls = append(batch.ToolCalls, boundaryPropose("queued-write").ToolCalls[0])
			}
			provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
				batch,
				textResponse(rootActionResponse(domain.RootActionFinish, "New request completed", "done", "")),
			}}
			var threadStore application.ThreadStore = st
			historical := scenario == "historical" || scenario == "replaced lease" || scenario == "pending write"
			if historical {
				threadStore = &historicalFailedTurnStore{st}
			}
			// Stop after every read entered the gateway, before any result can commit.
			hold, release := context.WithCancel(ctx)
			defer release()
			checker := &interruptedReadChecker{Checker: policy.NewDefaultChecker(), started: make(chan struct{}), release: hold.Done()}
			turns := toolBoundaryServiceWithPolicy(st, threadStore, provider, checker)
			done := make(chan error, 1)
			go func() { _, err := turns.Execute(ctx, input); done <- err }()
			for range reads {
				awaitTurnSignal(t, checker.started)
			}
			state, err := turns.ExecutionState(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = turns.Interrupt(ctx, input.ThreadID, state.ExecutionID); err != nil {
				t.Fatal(err)
			}
			release()
			err = awaitTurnResult(t, done)
			var failed *application.ThreadTurnFailedError
			if historical {
				if err == nil || errors.As(err, &failed) {
					t.Fatalf("expected an unsealed historical cancellation: %v", err)
				}
			} else if !errors.As(err, &failed) || failed.Failure.ErrorCode != string(apperror.CodeCancelled) {
				t.Fatalf("stop did not seal a cancelled turn: %v", err)
			}
			if scenario == "replaced lease" {
				lease, err := st.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{
					RunID: run.ID, OwnerID: "new-owner", TTL: time.Minute})
				if err != nil {
					t.Fatal(err)
				}
				if _, _, err = st.ReleaseRunExecutionLease(ctx, lease.Lease); err != nil {
					t.Fatal(err)
				}
			}

			resumed := toolBoundaryServiceWithPolicy(st, st, provider, checker)
			next := input
			next.Content, next.OperationKey = "Continue without reading", "stop-workspace-next"
			continued, err := resumed.Execute(ctx, next)
			rounds, listErr := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, 2)
			if listErr != nil || len(rounds) != 1 || len(rounds[0].Calls) != len(batch.ToolCalls) {
				t.Fatalf("unexpected tool journal: %#v err=%v", rounds, listErr)
			}
			if scenario == "replaced lease" || scenario == "pending write" {
				if apperror.CodeOf(err) != apperror.CodeFailedPrecondition || !strings.Contains(err.Error(), "unresolved tool work") ||
					len(provider.Requests()) != 1 || int(checker.calls.Load()) != reads {
					t.Fatalf("unresolved work did not block the new turn: %v", err)
				}
				for _, call := range rounds[0].Calls {
					if call.Status != domain.SupervisorToolPending {
						t.Fatalf("partially settled an unsafe batch: %#v", call)
					}
				}
				return
			}
			if err != nil || continued.Submission.Run.ID != run.ID || continued.Submission.Message.Status != domain.OperatorSteeringCommitted {
				t.Fatalf("new input could not continue the same Run: %v", err)
			}
			replay, err := resumed.Execute(ctx, input)
			if !errors.As(err, &failed) || failed.Failure.ErrorCode != string(apperror.CodeCancelled) ||
				!replay.Replayed || replay.Execution == nil || replay.Execution.Handoff.Result == nil ||
				len(provider.Requests()) != 2 || int(checker.calls.Load()) != reads {
				t.Fatalf("original key lost cancellation or repeated work: model=%d tools=%d err=%v", len(provider.Requests()), checker.calls.Load(), err)
			}
			for _, call := range rounds[0].Calls {
				if call.Status != domain.SupervisorToolFailed || call.ErrorCode != string(apperror.CodeCancelled) ||
					!call.CompletedAt.Equal(replay.Execution.Handoff.Result.CompletedAt) {
					t.Fatalf("unexpected workspace read outcome: %#v", call)
				}
			}
			timeline, err := st.ListRunEvents(ctx, run.ID)
			if err != nil || !rounds[0].Complete() || countEventType(timeline, events.SupervisorToolExecutionStartedEvent) != reads ||
				countEventType(timeline, events.SupervisorToolExecutionCompletedEvent) != reads ||
				countEventType(timeline, events.SupervisorToolResultEvent) != reads ||
				countEventType(timeline, events.SupervisorToolCompleteEvent) != 1 || countEventType(timeline, events.ThreadTurnFailedEvent) != 1 {
				t.Fatalf("missing or duplicated cancellation events: %v", err)
			}
		})
	}
}
