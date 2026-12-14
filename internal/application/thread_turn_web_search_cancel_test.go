package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/webevidence"
)

func TestThreadTurnInterruptedWebSearch(t *testing.T) {
	for _, scenario := range []string{"live", "historical", "replaced lease"} {
		t.Run(scenario, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			st, err := store.Open(filepath.Join(t.TempDir(), "stop.db"))
			if err != nil {
				t.Fatal(err)
			}
			defer st.Close()
			_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
				Goal: "search a public source", Profile: "review", Surface: "code", Phase: "deliver",
				ModelRoute: "tool-loop/model", Interactive: true, NetworkMode: "allowlist",
				AllowedTargets: []string{"search.example.com"},
				Budget:         domain.Budget{MaxTurns: 4, MaxToolCalls: 8},
			})
			if err != nil {
				t.Fatal(err)
			}
			provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
				toolBatchResponse(
					llm.ToolCall{ID: "in-flight", Name: "web_search", Arguments: json.RawMessage(`{"version":"web_search.v1","query":"specification","limit":1}`)},
					llm.ToolCall{ID: "queued", Name: "web_search", Arguments: json.RawMessage(`{"version":"web_search.v1","query":"examples","limit":1}`)},
				),
				textResponse(rootActionResponse(domain.RootActionFinish, "New request completed", "done", "")),
			}}
			router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
			router.RegisterProvider(provider)
			search := newLeaseBlockingSearchProvider()
			defer search.unblock()
			handoff := application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).
				WithWebEvidence(webevidence.NewService(st, search, nil))
			lifecycle := application.NewRunLifecycleControlService(st)
			var threadStore application.ThreadStore = st
			if scenario != "live" {
				threadStore = &historicalFailedTurnStore{st}
			}
			turns := application.NewThreadTurnService(threadStore, lifecycle, handoff)
			request := application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion,
				ThreadID: domain.InitialThreadID(run.ID), Content: "Find the specification",
				OperationKey: "stop-search-first", RequestedBy: "test_operator"}
			done := make(chan error, 1)
			go func() { _, err := turns.Execute(ctx, request); done <- err }()
			awaitTurnSignal(t, search.started)
			state, err := turns.ExecutionState(ctx, request.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = turns.Interrupt(ctx, request.ThreadID, state.ExecutionID); err != nil {
				t.Fatal(err)
			}
			err = awaitTurnResult(t, done)
			var failed *application.ThreadTurnFailedError
			if scenario == "live" {
				if !errors.As(err, &failed) || failed.Failure.ErrorCode != string(apperror.CodeCancelled) {
					t.Fatalf("stop did not seal a cancelled turn: %v", err)
				}
			} else {
				if err == nil || errors.As(err, &failed) {
					t.Fatalf("expected an unsealed historical cancellation: %v", err)
				}
				turns = application.NewThreadTurnService(st, lifecycle, handoff)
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
			next := request
			next.Content, next.OperationKey = "Continue without searching", "stop-search-next"
			continued, err := turns.Execute(ctx, next)
			if scenario == "replaced lease" {
				if apperror.CodeOf(err) != apperror.CodeFailedPrecondition || len(provider.Requests()) != 1 ||
					!strings.Contains(err.Error(), "unresolved tool work") {
					t.Fatalf("stale cancellation bypassed the lease fence: %v", err)
				}
				return
			}
			if err != nil || continued.Submission.Run.ID != run.ID || continued.Submission.Message.Status != domain.OperatorSteeringCommitted {
				t.Fatalf("new input could not continue the same Run: %v", err)
			}
			observed, err := st.InspectThreadTurnRequest(ctx, request.ThreadID, request.OperationKey, request.RequestedBy)
			if err != nil || !observed.Settled || observed.State != "failed" || observed.MessageStatus != domain.OperatorSteeringCommitted ||
				observed.Failure == nil || observed.Failure.ErrorCode != string(apperror.CodeCancelled) {
				t.Fatalf("original request did not retain its cancelled outcome: %#v err=%v", observed, err)
			}
			replay, err := turns.Execute(ctx, request)
			if !errors.As(err, &failed) || failed.Failure.EventSequence != observed.Failure.EventSequence ||
				!replay.Replayed || replay.Execution == nil || replay.Execution.Handoff.Result == nil ||
				len(provider.Requests()) != 2 || search.calls.Load() != 1 {
				t.Fatalf("the old key lost cancellation or repeated work: model=%d search=%d err=%v", len(provider.Requests()), search.calls.Load(), err)
			}
			rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, run.ID, 0, 3)
			if err != nil || len(rounds) != 1 || !rounds[0].Complete() || len(rounds[0].Calls) != 2 {
				t.Fatalf("incomplete search journal: %#v err=%v", rounds, err)
			}
			for _, call := range rounds[0].Calls {
				if call.Status != domain.SupervisorToolFailed || call.ErrorCode != string(apperror.CodeCancelled) ||
					!call.CompletedAt.Equal(replay.Execution.Handoff.Result.CompletedAt) {
					t.Fatalf("unexpected search outcome: %#v", call)
				}
			}
			timeline, err := st.ListRunEvents(ctx, run.ID)
			if err != nil || countEventType(timeline, events.SupervisorToolExecutionStartedEvent) != 1 ||
				countEventType(timeline, events.SupervisorToolExecutionCompletedEvent) != 1 ||
				countEventType(timeline, events.SupervisorToolResultEvent) != 2 ||
				countEventType(timeline, events.SupervisorToolCompleteEvent) != 1 ||
				countEventType(timeline, events.ThreadTurnFailedEvent) != 1 {
				t.Fatalf("missing or duplicated cancellation events: %v", err)
			}
		})
	}
}
