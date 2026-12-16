package application_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/approval"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestThreadFullReactivationAppliesAtRunningIdleBoundary(t *testing.T) {
	st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 20})
	capabilities := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	service := application.NewThreadExecutionPermissionService(st, capabilities)
	first, err := service.Change(t.Context(), application.ChangeThreadExecutionPermissionRequest{ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true, OperationKey: "full-before-interactive-reply", RequestedBy: "test_operator", Reason: "explicit initial Full confirmation"})
	if err != nil {
		t.Fatal(err)
	}
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{textResponse(rootActionResponse(domain.RootActionFinish, "Reply finished", "done", ""))}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffWithRuntime(st, router, policy.NewDefaultChecker(), application.RunRuntimeDependencies{ExecutionCapabilities: capabilities}).WithGeneratedContextCompaction(false)
	turns := application.NewThreadTurnServiceWithExecutionCapabilities(st, application.NewRunLifecycleControlService(st), execution, capabilities)
	if _, err := turns.Execute(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	currentRun, err := st.GetRun(t.Context(), run.ID)
	if err != nil || currentRun.Status != domain.RunRunning {
		t.Fatalf("fixture is not an idle live chat: %+v %v", currentRun, err)
	}
	checkpoint, found, err := st.GetSupervisorCheckpoint(t.Context(), run.ID)
	if err != nil || !found || checkpoint.Phase != domain.SupervisorIdle {
		t.Fatalf("fixture checkpoint not idle: %+v %v", checkpoint, err)
	}
	lease, found, err := st.GetRunExecutionLease(t.Context(), run.ID)
	if err != nil || found && lease.ActiveAt(time.Now().UTC()) {
		t.Fatalf("fixture lease still active: %+v %v", lease, err)
	}
	before, err := st.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	cold := capabilities
	cold.RuntimeAuthority = domain.NewExecutionPermissionRuntimeAuthority()
	coldService := application.NewThreadExecutionPermissionService(st, cold)
	if cold.RuntimeAuthority.AllowsThreadFullAccess(first.Permission, &before) {
		t.Fatal("a cold process restored Full without confirmation")
	}
	request := application.ChangeThreadExecutionPermissionRequest{ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true, OperationKey: "full-reactivation-after-reply", RequestedBy: "test_operator", Reason: "explicitly reactivate Full in this chat"}
	result, err := coldService.Change(t.Context(), request)
	if err != nil {
		t.Fatal(err)
	}
	after, err := st.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil || result.CurrentRunEffect != domain.ThreadExecutionPermissionApplied || after.ID == before.ID || after.Revision != before.Revision+1 || !cold.RuntimeAuthority.AllowsThreadFullAccess(result.Permission, &after) || !cold.AllowsSnapshot(after) {
		t.Fatalf("idle Full reconfirmation did not activate current snapshots: result=%+v before=%+v after=%+v err=%v", result, before, after, err)
	}
	generation, active := cold.FullAccessGeneration(after)
	if !active || cold.AllowsSnapshot(before) {
		t.Fatal("reactivation reused the old Run snapshot")
	}
	replayed, err := coldService.Change(t.Context(), request)
	if now, ok := cold.FullAccessGeneration(after); err != nil || !replayed.Replayed || !ok || now != generation {
		t.Fatalf("exact retry rotated Full authority: result=%+v generation=%d current=%d err=%v", replayed, generation, now, err)
	}
	currentRun, err = st.GetRun(t.Context(), run.ID)
	if err != nil || currentRun.Status != domain.RunRunning || len(provider.Requests()) != 1 {
		t.Fatalf("permission confirmation changed lifecycle or called a model: run=%+v requests=%d err=%v", currentRun, len(provider.Requests()), err)
	}
}

func TestThreadFullReactivationRejectsBusyRunWithoutPartialCommit(t *testing.T) {
	for _, busy := range []string{"lease", "prepared_input", "terminal"} {
		t.Run(busy, func(t *testing.T) {
			st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 20})
			capabilities := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
			service := application.NewThreadExecutionPermissionService(st, capabilities)
			first, err := service.Change(t.Context(), application.ChangeThreadExecutionPermissionRequest{ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true, OperationKey: "full-before-busy-reconfirmation", RequestedBy: "test_operator", Reason: "initial Full confirmation"})
			if err != nil {
				t.Fatal(err)
			}
			before, err := st.GetRunExecutionPermission(t.Context(), run.ID)
			if err != nil {
				t.Fatal(err)
			}
			generation, _ := capabilities.FullAccessGeneration(before)
			if _, err = application.NewRunService(st).Start(t.Context(), run.ID); err != nil {
				t.Fatal(err)
			}
			switch busy {
			case "lease", "prepared_input":
				lease, err := st.AcquireRunExecutionLease(t.Context(), domain.AcquireRunExecutionLeaseRequest{RunID: run.ID, OwnerID: "concurrent-execution", TTL: time.Minute})
				if err != nil {
					t.Fatal(err)
				}
				if busy == "prepared_input" {
					queued, err := st.EnqueueOperatorSteering(t.Context(), domain.EnqueueOperatorSteeringRequest{RunID: run.ID, SessionID: run.SessionID, Content: "pending execution", OperationKey: "busy-full-prepared-input", RequestedBy: "test_operator"})
					if err != nil {
						t.Fatal(err)
					}
					if _, err = st.BeginSupervisorSteeringTurnForMessage(t.Context(), lease.Lease, queued.Message.ID); err != nil {
						t.Fatal(err)
					}
					if _, _, err = st.ReleaseRunExecutionLease(t.Context(), lease.Lease); err != nil {
						t.Fatal(err)
					}
				}
			case "terminal":
				now := time.Now().UTC()
				if err := st.CreateTerminalSession(t.Context(), store.TerminalSessionRecord{ID: "busy-full-terminal", ProtocolVersion: "user_terminal_session.v1", RunID: run.ID, WorkspaceID: "ws-tool-boundary", State: "running", Cwd: ".", Columns: 80, Rows: 24, CreatedAt: now, LastActivityAt: now}); err != nil {
					t.Fatal(err)
				}
			}
			_, err = service.Change(t.Context(), application.ChangeThreadExecutionPermissionRequest{ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true, OperationKey: "blocked-full-reconfirmation", RequestedBy: "test_operator", Reason: "do not rotate a busy Full Run"})
			if apperror.CodeOf(err) != apperror.CodeFailedPrecondition {
				t.Fatalf("busy %s did not reject reconfirmation: %v", busy, err)
			}
			after, getErr := st.GetRunExecutionPermission(t.Context(), run.ID)
			thread, getThreadErr := st.GetThreadExecutionPermission(t.Context(), input.ThreadID)
			if getErr != nil || getThreadErr != nil || after.ID != before.ID || thread.ID != first.Permission.ID {
				t.Fatalf("busy rejection partially committed permission: before=%+v after=%+v thread=%+v err=%v/%v", before, after, thread, getErr, getThreadErr)
			}
			if now, ok := capabilities.FullAccessGeneration(before); !ok || now != generation {
				t.Fatal("rejected reconfirmation changed existing runtime activation")
			}
		})
	}
}

func TestDeferredSameFullConfirmationBindsNextExplicitInputWithoutRevokingBusyRun(t *testing.T) {
	st, run, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 20})
	capabilities := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
		RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	service := application.NewThreadExecutionPermissionService(st, capabilities)
	if _, err := service.Change(t.Context(), application.ChangeThreadExecutionPermissionRequest{
		ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true, OperationKey: "full-before-approval-wait",
		RequestedBy: "test_operator", Reason: "initial explicit Full confirmation",
	}); err != nil {
		t.Fatal(err)
	}
	current, err := st.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	generation, _ := capabilities.FullAccessGeneration(current)
	fence, err := capabilities.RuntimeAuthority.IssueRunAuthorizationFence(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	run, err = application.NewRunService(st).Start(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := st.AcquireRunExecutionLease(t.Context(), domain.AcquireRunExecutionLeaseRequest{RunID: run.ID, OwnerID: "waiting-approval-owner", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	checker := policy.NewDefaultChecker()
	gateway := toolgateway.New(st, checker)
	outcome, err := gateway.Invoke(t.Context(), toolgateway.ToolCall{Name: toolgateway.ShellTool,
		Arguments: map[string]string{"command": "echo review"}, RunID: run.ID, SessionID: run.SessionID,
		WorkspaceID: "ws-tool-boundary", RequestedBy: "test_operator"})
	if err != nil || outcome.Proposal == nil {
		t.Fatalf("request tool approval: %+v, %v", outcome, err)
	}
	record, err := st.GetApprovalByProposal(t.Context(), outcome.Proposal.ID)
	if err != nil || record.Status != approval.StatusPending {
		t.Fatalf("pending approval: %+v, %v", record, err)
	}
	if err := run.Transition(domain.RunWaitingApproval, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	status, err := events.New(run.ID, run.MissionID, events.RunStatusChangedEvent, "run_service", run.ID,
		map[string]any{"from": domain.RunRunning, "to": domain.RunWaitingApproval, "reason": "existing execution awaits approval"})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.TransitionRun(t.Context(), run, domain.RunRunning, status); err != nil {
		t.Fatal(err)
	}
	request := application.ChangeThreadExecutionPermissionRequest{ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true,
		OperationKey: "full-confirmed-during-approval-wait", RequestedBy: "test_operator", Reason: "explicitly confirm Full for future input"}
	pending, err := service.Change(t.Context(), request)
	if err != nil || pending.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred ||
		!capabilities.RuntimeAuthority.AllowsThreadFullAccess(pending.Permission, nil) {
		t.Fatalf("deferred Full confirmation lost its future grant: %+v err=%v", pending, err)
	}
	if !capabilities.RuntimeAuthority.AllowsFullAccessGeneration(current, generation) ||
		!capabilities.RuntimeAuthority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatal("deferred confirmation revoked the busy Full Run")
	}
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{textResponse(rootActionResponse(domain.RootActionFinish, "Current Run replied after the wait", "done", ""))}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffWithRuntime(st, router, policy.NewDefaultChecker(), application.RunRuntimeDependencies{ExecutionCapabilities: capabilities}).WithGeneratedContextCompaction(false)
	turns := application.NewThreadTurnServiceWithExecutionCapabilities(st, application.NewRunLifecycleControlService(st), execution, capabilities)
	queued, err := turns.Execute(t.Context(), input)
	if err != nil || queued.Submission.Thread.ID != input.ThreadID || queued.Submission.Run.ID != run.ID ||
		queued.Submission.Run.SessionID != run.SessionID || queued.Submission.SuccessorCreated ||
		queued.Submission.Run.Status != domain.RunWaitingApproval || queued.Submission.Message.Status != domain.OperatorSteeringPending ||
		queued.Execution != nil || queued.ExecutionStarted || queued.ModelCalled || queued.ToolCalled || len(provider.Requests()) != 0 {
		t.Fatalf("a queued input displaced the leased approval wait: %+v err=%v", queued, err)
	}
	waiting, err := st.GetApprovalByProposal(t.Context(), outcome.Proposal.ID)
	if err != nil || waiting.ID != record.ID || waiting.Version != record.Version || waiting.Status != approval.StatusPending {
		t.Fatalf("queueing changed the existing approval: %+v err=%v", waiting, err)
	}
	owner, found, err := st.GetRunExecutionLease(t.Context(), run.ID)
	if err != nil || !found || !owner.ActiveAt(time.Now().UTC()) || owner.LeaseID != lease.Lease.LeaseID ||
		owner.Generation != lease.Lease.Generation || owner.OwnerID != lease.Lease.OwnerID {
		t.Fatalf("queueing changed the active owner: %+v err=%v", owner, err)
	}
	unchanged, err := st.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil || unchanged.ID != current.ID || !capabilities.RuntimeAuthority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatalf("queued input changed current permission or fence: %+v err=%v", unchanged, err)
	}
	if _, _, err := st.ReleaseRunExecutionLease(t.Context(), lease.Lease); err != nil {
		t.Fatal(err)
	}
	decision, err := application.NewApprovalControlService(st, gateway, checker).Decide(t.Context(), application.DecideApprovalControlRequest{
		Version: application.ApprovalControlProtocolVersion, RunID: run.ID, ApprovalID: record.ID, Action: application.ApprovalControlApproveOnce,
		OperationKey: "resolve-before-full-successor", ReviewedBy: "test_operator",
	})
	if err != nil || decision.Approval.Status != approval.StatusApproved {
		t.Fatalf("resolve tool approval: %+v, %v", decision, err)
	}
	if _, err := application.NewRunService(st).Resume(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	result, err := turns.Execute(t.Context(), input)
	if err != nil || result.Submission.Run.ID != run.ID || result.Submission.Run.SessionID != run.SessionID ||
		result.Submission.SuccessorCreated || result.Submission.Message.ID != queued.Submission.Message.ID || len(provider.Requests()) != 1 {
		t.Fatalf("same-mode deferred grant required a successor after the wait ended: run=%s requests=%d err=%v", result.Submission.Run.ID, len(provider.Requests()), err)
	}
	bound, err := st.GetRunExecutionPermission(t.Context(), result.Submission.Run.ID)
	if err != nil || bound.ID == current.ID || !capabilities.RuntimeAuthority.AllowsThreadFullAccess(pending.Permission, &bound) ||
		capabilities.RuntimeAuthority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatalf("same-mode Full did not rotate the current Run binding: %+v err=%v", bound, err)
	}
}

func TestThreadFullAccessColdStartRequiresExplicitSameModeReconfirmation(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "thread-full-reactivation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	_, run, err := application.NewRunService(state).Create(ctx,
		application.CreateRunRequest{Goal: "verify current Thread Full reactivation",
			Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := state.GetThreadByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	capabilities := domain.ExecutionPermissionRuntimeCapabilities{
		WorkspaceSandboxEnabled: true, OperatorApprovalEnabled: true,
		DangerFullAccessEnabled: true, RuntimeAuthority: authority,
	}
	service := application.NewThreadExecutionPermissionService(state, capabilities)
	first, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionFull),
		OperationKey: "thread-full-first-confirmation-0001", RequestedBy: "test_operator",
		Reason: "confirm Full Access for the current task", ConfirmFull: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	firstRun, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || !authority.AllowsThreadFullAccess(first.Permission, &firstRun) {
		t.Fatalf("first Thread Full activation failed: run=%+v err=%v", firstRun, err)
	}
	firstGeneration, active := capabilities.FullAccessGeneration(firstRun)
	if !active {
		t.Fatal("first Thread Full activation has no Run generation")
	}
	// A cold exact replay can bind the same snapshot to the same numeric
	// generation in a fresh process; its runtime epoch must still differ.
	freshAuthority := domain.NewExecutionPermissionRuntimeAuthority()
	// A separate startup can have one prior runtime revocation before replay,
	// making its next numeric generation equal to the old process's value.
	freshAuthority.RevokeRun("run-unrelated-prior-revocation")
	freshCapabilities := capabilities
	freshCapabilities.RuntimeAuthority = freshAuthority
	freshService := application.NewThreadExecutionPermissionService(state, freshCapabilities)
	coldReplay, err := freshService.Change(ctx,
		application.ChangeThreadExecutionPermissionRequest{
			ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "thread-full-first-confirmation-0001", RequestedBy: "test_operator",
			Reason: "confirm Full Access for the current task", ConfirmFull: true,
		})
	if err != nil || !coldReplay.Replayed || coldReplay.Permission.ID != first.Permission.ID {
		t.Fatalf("fresh process exact replay=%+v err=%v", coldReplay, err)
	}
	if after, allowed := freshCapabilities.FullAccessGeneration(firstRun); !allowed ||
		after != firstGeneration || freshAuthority.RuntimeEpoch() == authority.RuntimeEpoch() {
		t.Fatalf("fresh process replay did not establish a distinct epoch: first_generation=%d fresh_generation=%d first_epoch=%s fresh_epoch=%s allowed=%t",
			firstGeneration, after, authority.RuntimeEpoch(), freshAuthority.RuntimeEpoch(), allowed)
	}

	authority.RevokeThread(threadRecord.ID)
	inspected, err := service.Inspect(ctx, threadRecord.ID)
	if err != nil {
		t.Fatal(err)
	}
	if authority.AllowsThreadFullAccess(inspected.Permission,
		&inspected.CurrentRunPermission) {
		t.Fatal("reading a historical Full preference recreated runtime authority")
	}

	reconfirmed, err := service.Change(ctx,
		application.ChangeThreadExecutionPermissionRequest{
			ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "thread-full-second-confirmation-0001", RequestedBy: "test_operator",
			Reason:      "explicitly reactivate Full Access for the current task",
			ConfirmFull: true,
		})
	if err != nil {
		t.Fatal(err)
	}
	reconfirmedRun, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || reconfirmed.Permission.Revision <= first.Permission.Revision ||
		reconfirmedRun.ID == firstRun.ID || reconfirmedRun.Revision <= firstRun.Revision ||
		!authority.AllowsThreadFullAccess(reconfirmed.Permission, &reconfirmedRun) ||
		!capabilities.AllowsSnapshot(reconfirmedRun) {
		t.Fatalf("same-mode Full reconfirmation did not bind the current snapshots: result=%+v run=%+v err=%v",
			reconfirmed, reconfirmedRun, err)
	}
	generation, active := capabilities.FullAccessGeneration(reconfirmedRun)
	if !active || generation == 0 {
		t.Fatal("same-mode Full reconfirmation did not expose its live generation")
	}
	replayed, err := service.Change(ctx,
		application.ChangeThreadExecutionPermissionRequest{
			ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionFull),
			OperationKey: "thread-full-second-confirmation-0001", RequestedBy: "test_operator",
			Reason:      "explicitly reactivate Full Access for the current task",
			ConfirmFull: true,
		})
	if err != nil || !replayed.Replayed {
		t.Fatalf("same-mode Full retry was not replayed: result=%+v err=%v", replayed, err)
	}
	if after, allowed := capabilities.FullAccessGeneration(reconfirmedRun); !allowed || after != generation {
		t.Fatalf("idempotent Full replay rotated its live generation: before=%d after=%d allowed=%t",
			generation, after, allowed)
	}
}

func TestThreadExecutionPermissionExactAutoReplayPreservesAuthorizationFence(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "thread-auto-replay.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	_, run, err := application.NewRunService(state).Create(ctx,
		application.CreateRunRequest{Goal: "verify Auto replay fencing",
			Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := state.GetThreadByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	service := application.NewThreadExecutionPermissionService(state,
		domain.ExecutionPermissionRuntimeCapabilities{
			OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
			RuntimeAuthority: authority,
		})
	request := application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionAuto),
		OperationKey: "thread-auto-replay-operation-0001", RequestedBy: "test_operator",
		Reason: "select Auto for the current task",
	}
	first, err := service.Change(ctx, request)
	if err != nil {
		t.Fatal(err)
	}
	fence, err := authority.IssueRunAuthorizationFence(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	replayed, err := service.Change(ctx, request)
	if err != nil || !replayed.Replayed || replayed.Permission.ID != first.Permission.ID {
		t.Fatalf("exact Thread Auto replay=%+v err=%v", replayed, err)
	}
	if !authority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatal("exact Thread Auto replay rotated its current Run fence")
	}
}

func TestThreadExecutionPermissionFreshSameAutoPreservesAuthorizationFence(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "thread-auto-fresh-reaffirmation.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	_, run, err := application.NewRunService(state).Create(ctx,
		application.CreateRunRequest{Goal: "verify fresh Auto reaffirmation fencing",
			Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := state.GetThreadByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	service := application.NewThreadExecutionPermissionService(state,
		domain.ExecutionPermissionRuntimeCapabilities{
			OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
			RuntimeAuthority: authority,
		})
	first, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionAuto),
		OperationKey: "thread-auto-fresh-first-0001", RequestedBy: "test_operator",
		Reason: "select Auto for this task",
	})
	if err != nil {
		t.Fatal(err)
	}
	before, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	fence, err := authority.IssueRunAuthorizationFence(run.ID)
	if err != nil {
		t.Fatal(err)
	}
	reaffirmed, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionAuto),
		OperationKey: "thread-auto-fresh-second-0001", RequestedBy: "test_operator",
		Reason: "reaffirm Auto for this task",
	})
	if err != nil {
		t.Fatal(err)
	}
	after, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || reaffirmed.Replayed ||
		reaffirmed.Permission.Revision <= first.Permission.Revision ||
		reaffirmed.CurrentRunEffect != domain.ThreadExecutionPermissionApplied ||
		after.ID != before.ID || after.Revision != before.Revision {
		t.Fatalf("fresh Auto reaffirmation changed the Run snapshot: result=%+v before=%+v after=%+v err=%v",
			reaffirmed, before, after, err)
	}
	if !authority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatal("fresh same-mode Auto operation revoked the unchanged Run fence")
	}
}

func TestDeferredThreadEscalationPreservesCurrentRunAuthorizationFence(t *testing.T) {
	ctx := context.Background()
	state, err := store.Open(filepath.Join(t.TempDir(), "thread-deferred-fence.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = state.Close() })
	_, run, err := application.NewRunService(state).Create(ctx,
		application.CreateRunRequest{Goal: "preserve current authority while deferring Full",
			Profile: "code", Budget: domain.Budget{MaxTurns: 2}})
	if err != nil {
		t.Fatal(err)
	}
	threadRecord, err := state.GetThreadByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	authority := domain.NewExecutionPermissionRuntimeAuthority()
	capabilities := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true, DangerFullAccessEnabled: true,
		RuntimeAuthority: authority,
	}
	service := application.NewThreadExecutionPermissionService(state, capabilities)
	auto, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionAuto),
		OperationKey: "thread-deferred-auto-operation-0001", RequestedBy: "test_operator",
		Reason: "establish the current Auto preference",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := application.NewRunService(state).Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	autoRun, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || autoRun.Mode != domain.RunExecutionPermissionAuto ||
		authority.AllowsThreadFullAccess(auto.Permission, &autoRun) {
		t.Fatalf("Auto preference unexpectedly granted Full authority: permission=%+v err=%v", autoRun, err)
	}
	fence, err := authority.IssueRunAuthorizationFence(run.ID)
	if err != nil {
		t.Fatal(err)
	}

	lease := acquireTestRunExecutionLease(t, ctx, state, run.ID)
	if _, err := state.BeginSupervisorTurn(ctx, lease, "hold the current approval snapshot"); err != nil {
		t.Fatal(err)
	}
	full, err := service.Change(ctx, application.ChangeThreadExecutionPermissionRequest{
		ThreadID: threadRecord.ID, Mode: string(domain.RunExecutionPermissionFull),
		OperationKey: "thread-deferred-full-operation-0001", RequestedBy: "test_operator",
		Reason: "use Full at the next safe boundary", ConfirmFull: true,
	})
	if err != nil || full.CurrentRunEffect != domain.ThreadExecutionPermissionDeferred {
		t.Fatalf("Full preference was not deferred: result=%+v err=%v", full, err)
	}
	if !authority.AllowsRunAuthorizationFence(run.ID, fence) {
		t.Fatal("deferred preference rotated the current Run authorization fence")
	}
	current, err := state.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || current.ID != autoRun.ID || current.Mode != domain.RunExecutionPermissionAuto {
		t.Fatalf("deferred preference changed current Run permission: %+v err=%v", current, err)
	}
	if authority.AllowsThreadFullAccess(full.Permission, &current) {
		t.Fatal("deferred Full preference activated authority for the current Auto Run")
	}
	if !authority.AllowsThreadFullAccess(full.Permission, nil) {
		t.Fatal("explicit deferred Full confirmation did not activate the future Thread preference")
	}
}
