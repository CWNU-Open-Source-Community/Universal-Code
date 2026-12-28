package application_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/hooks"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

func promptTestDigest(value string) string {
	digest := sha256.Sum256([]byte(value))
	return hex.EncodeToString(digest[:])
}

type promptHookAuditSink struct {
	records []hooks.AuditRecord
}

func (s *promptHookAuditSink) RecordHookAudit(_ context.Context, record hooks.AuditRecord) error {
	s.records = append(s.records, record)
	return nil
}

func promptHookEngine(t *testing.T, sink *promptHookAuditSink, action hooks.Action) *hooks.Engine {
	t.Helper()
	engine := hooks.NewEngine(sink)
	declaration := hooks.Declaration{ProtocolVersion: hooks.ProtocolVersion,
		ID: "prompt-guard", Event: hooks.UserPromptSubmit, Action: action,
		FailurePolicy: hooks.FailureContinue, TimeoutMillis: 100}
	if action == hooks.ActionDeny || action == hooks.ActionAnnotate {
		declaration.Message = "prompt rejected by operator hook"
	}
	if err := engine.Replace([]hooks.Registration{{PluginID: "guard-plugin",
		PluginFingerprint: promptTestDigest("plugin"), Declaration: declaration}}); err != nil {
		t.Fatal(err)
	}
	return engine
}

func openPromptHookStore(t *testing.T, name string) *store.SQLiteStore {
	t.Helper()
	base, err := store.Open(filepath.Join(t.TempDir(), name))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = base.Close() })
	return base
}

func promptHookRun(t *testing.T, base *store.SQLiteStore, goal string) domain.Run {
	t.Helper()
	ctx := t.Context()
	_, created, err := application.NewRunService(base).Create(ctx,
		application.CreateRunRequest{Goal: goal, Profile: "review", Interactive: true,
			ModelRoute: "lifecycle-test/model", Budget: domain.Budget{MaxTurns: 4}})
	if err != nil {
		t.Fatal(err)
	}
	return created
}

func TestThreadTurnUserPromptSubmitFiresOncePerTurn(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-count.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook counting")
	provider := &lifecycleProvider{responses: []string{
		rootActionResponse(domain.RootActionFinish, "Delivery is ready.", "done", ""),
	}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffService(base, router, policy.NewDefaultChecker())
	sink := &promptHookAuditSink{}
	engine := promptHookEngine(t, sink, hooks.ActionRecord)
	turns := application.NewThreadTurnService(base,
		application.NewRunLifecycleControlService(base), execution).WithLifecycleHooks(engine)
	if _, err := turns.Execute(ctx, application.ExecuteThreadTurnRequest{
		Version:  domain.ThreadMessageProtocolVersion,
		ThreadID: domain.InitialThreadID(created.ID), Content: "Finish this turn.",
		OperationKey: "prompt-hook-count-key", RequestedBy: "thread_turn_test_operator"}); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, record := range sink.records {
		if record.Event == hooks.UserPromptSubmit {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("user_prompt_submit fired %d times per turn", count)
	}
}

func TestThreadTurnUserPromptSubmitDenyRejectsBeforePersistence(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-deny.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook deny")
	provider := &lifecycleProvider{responses: []string{
		rootActionResponse(domain.RootActionFinish, "Delivery is ready.", "done", ""),
	}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffService(base, router, policy.NewDefaultChecker())
	sink := &promptHookAuditSink{}
	engine := promptHookEngine(t, sink, hooks.ActionDeny)
	turns := application.NewThreadTurnService(base,
		application.NewRunLifecycleControlService(base), execution).WithLifecycleHooks(engine)
	_, err := turns.Execute(ctx, application.ExecuteThreadTurnRequest{
		Version:  domain.ThreadMessageProtocolVersion,
		ThreadID: domain.InitialThreadID(created.ID), Content: "Finish this turn.",
		OperationKey: "prompt-hook-deny-key", RequestedBy: "thread_turn_test_operator"})
	if apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("denied prompt submission err=%v", err)
	}
	messages, listErr := base.ListSessionMessages(ctx, created.SessionID, true)
	if listErr != nil {
		t.Fatal(listErr)
	}
	for _, message := range messages {
		if message.Role == "user" {
			t.Fatalf("denied prompt was persisted before the boundary: %#v", message)
		}
	}
	if len(sink.records) != 1 || sink.records[0].Rejected == nil || !*sink.records[0].Rejected {
		t.Fatalf("denial audit records=%#v", sink.records)
	}
}

func TestThreadServiceSubmitFiresUserPromptSubmitOnce(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-cli.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook cli")
	sink := &promptHookAuditSink{}
	engine := promptHookEngine(t, sink, hooks.ActionRecord)
	service := application.NewThreadService(base).WithLifecycleHooks(engine)
	if _, err := service.Submit(ctx, application.SubmitThreadMessageRequest{
		Version:  domain.ThreadMessageProtocolVersion,
		ThreadID: domain.InitialThreadID(created.ID), Content: "Direct CLI submission.",
		OperationKey: "prompt-hook-cli-key", RequestedBy: "cli_thread_operator"}); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, record := range sink.records {
		if record.Event == hooks.UserPromptSubmit {
			count++
		}
	}
	if count != 1 {
		t.Fatalf("CLI submission fired user_prompt_submit %d times", count)
	}
}

func TestSessionMessageSubmissionDenyRejectsBeforeQueueing(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-steering.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook steering")
	sink := &promptHookAuditSink{}
	engine := promptHookEngine(t, sink, hooks.ActionDeny)
	service := application.NewSessionMessageSubmissionService(base).WithLifecycleHooks(engine)
	_, err := service.Submit(ctx, application.SubmitSessionMessageRequest{
		Version: domain.SessionMessageSubmissionProtocolVersion, SessionID: created.SessionID,
		Content: "correct the current task", OperationKey: "prompt-hook-steering-key",
		RequestedBy: "http_session_operator"})
	if apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("denied steering submission err=%v", err)
	}
	if len(sink.records) != 1 || sink.records[0].Rejected == nil || !*sink.records[0].Rejected {
		t.Fatalf("denial audit records=%#v", sink.records)
	}
}

func TestSessionRunChatUserPromptSubmitDenyRejects(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-chat.db")
	ctx := context.Background()
	created := promptHookRun(t, base, "prompt hook chat")
	provider := &lifecycleProvider{responses: []string{
		rootActionResponse(domain.RootActionFinish, "Delivery is ready.", "done", ""),
	}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	sink := &promptHookAuditSink{}
	engine := promptHookEngine(t, sink, hooks.ActionDeny)
	executor := application.NewSessionRunChatExecutor(base, router,
		policy.NewDefaultChecker()).WithLifecycleHooks(engine)
	sess, err := base.GetSession(ctx, created.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = executor.ExecuteSessionTurn(ctx, sess, "run this prompt"); apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("denied session chat submission err=%v", err)
	}
	if len(sink.records) != 1 || sink.records[0].Rejected == nil || !*sink.records[0].Rejected {
		t.Fatalf("session chat denial audit records=%#v", sink.records)
	}
}

func TestUserPromptSubmitScriptHookFailsClosedWithoutExecutor(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-fail.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook fail closed")
	engine := hooks.NewEngine(nil)
	if err := engine.Replace([]hooks.Registration{{PluginID: hooks.OperatorPluginID,
		PluginFingerprint: promptTestDigest("script"), Declaration: hooks.Declaration{
			ProtocolVersion: hooks.ProtocolVersion, ID: "script-guard",
			Event: hooks.UserPromptSubmit, Action: hooks.ActionScript,
			FailurePolicy: hooks.FailureDeny, TimeoutMillis: 100,
			Script: &hooks.ScriptSpec{Interpreter: "python", Path: "missing.py",
				SHA256: promptTestDigest("script")}}}}); err != nil {
		t.Fatal(err)
	}
	service := application.NewThreadService(base).WithLifecycleHooks(engine)
	_, err := service.Submit(ctx, application.SubmitThreadMessageRequest{
		Version:  domain.ThreadMessageProtocolVersion,
		ThreadID: domain.InitialThreadID(created.ID), Content: "run the script hook",
		OperationKey: "prompt-hook-fail-key", RequestedBy: "cli_thread_operator"})
	// The missing executor fails the script hook closed, which denies the
	// submission with the fixed policy text instead of surfacing an
	// unavailable error.
	if apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("unavailable script executor did not fail the submission closed: err=%v", err)
	}
}

var _ = session.NewManager

type capturingScriptExecutor struct {
	invocations []hooks.ScriptInvocation
	deny        func(hooks.ScriptInvocation) bool
}

func (c *capturingScriptExecutor) ExecuteScript(_ context.Context,
	invocation hooks.ScriptInvocation,
) (hooks.ScriptOutput, error) {
	c.invocations = append(c.invocations, invocation)
	return hooks.ScriptOutput{ProtocolVersion: hooks.ProtocolVersion,
		Denied: c.deny != nil && c.deny(invocation)}, nil
}

func promptScriptEngine(t *testing.T, executor hooks.ScriptExecutor) *hooks.Engine {
	t.Helper()
	engine := hooks.NewEngine(nil).WithScriptExecutor(executor)
	if err := engine.Replace([]hooks.Registration{{PluginID: hooks.OperatorPluginID,
		PluginFingerprint: promptTestDigest("script"), Declaration: hooks.Declaration{
			ProtocolVersion: hooks.ProtocolVersion, ID: "prompt-capture",
			Event: hooks.UserPromptSubmit, Action: hooks.ActionScript,
			FailurePolicy: hooks.FailureContinue, TimeoutMillis: 100,
			Script: &hooks.ScriptSpec{Interpreter: "python", Path: "check.py",
				SHA256: promptTestDigest("script")}}}}); err != nil {
		t.Fatal(err)
	}
	return engine
}

func TestThreadPromptHookDeniesSourceScopeBeforeReservation(t *testing.T) {
	ctx := t.Context()
	base := openPromptHookStore(t, "prompt-workspace.db")
	ws := store.WorkspaceRecord{ID: "workspace-prompt", Name: "prompt", RootPath: t.TempDir()}
	if err := base.SaveWorkspace(ctx, ws); err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(base).Create(ctx, application.CreateRunRequest{
		Goal: "test workspace policy", WorkspaceID: ws.ID, Profile: "review", Interactive: true,
		ModelRoute: "lifecycle-test/model", Budget: domain.Budget{MaxTurns: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	workspaceRule := func(inv hooks.ScriptInvocation) bool { return inv.WorkspaceID == ws.ID }
	for _, tc := range []struct {
		name, actor string
		deny        func(hooks.ScriptInvocation) bool
	}{
		{"tui-workspace", "tui_operator", workspaceRule},
		{"cli-workspace", "cli_thread_operator", workspaceRule},
		{"tui-run", "tui_operator", func(inv hooks.ScriptInvocation) bool { return inv.RunID == run.ID }},
		{"tui-session", "tui_operator", func(inv hooks.ScriptInvocation) bool {
			var payload hooks.UserPromptSubmitPayload
			return json.Unmarshal(inv.Payload, &payload) == nil && payload.SessionID == run.SessionID
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			actor := tc.actor
			executor := &capturingScriptExecutor{deny: tc.deny}
			engine := promptScriptEngine(t, executor)
			intent := domain.ThreadMessageIntentRequest{ThreadID: domain.InitialThreadID(run.ID),
				Content: "scoped denial", OperationKey: "prompt-scope-" + tc.name, RequestedBy: actor}
			var err error
			var wantRun, wantSession string
			if actor == "tui_operator" {
				wantRun, wantSession = run.ID, run.SessionID
				execution := application.NewRunExecutionHandoffService(base, llm.NewDefaultRouter(), policy.NewDefaultChecker())
				turns := application.NewThreadTurnService(base, application.NewRunLifecycleControlService(base), execution).WithLifecycleHooks(engine)
				_, err = turns.Execute(ctx, application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion,
					ThreadID: intent.ThreadID, Content: intent.Content, OperationKey: intent.OperationKey, RequestedBy: actor}.WithTerminalSubmission(run.SessionID, nil))
			} else {
				_, err = application.NewThreadService(base).WithLifecycleHooks(engine).Submit(ctx, application.SubmitThreadMessageRequest{
					Version: domain.ThreadMessageProtocolVersion, ThreadID: intent.ThreadID, Content: intent.Content,
					OperationKey: intent.OperationKey, RequestedBy: actor})
			}
			if apperror.CodeOf(err) != apperror.CodePolicyDenied || len(executor.invocations) != 1 {
				t.Fatalf("expected a single scoped denial, got %v and %d hook calls", err, len(executor.invocations))
			}
			inv := executor.invocations[0]
			var payload hooks.UserPromptSubmitPayload
			if err := json.Unmarshal(inv.Payload, &payload); err != nil {
				t.Fatal(err)
			}
			if inv.WorkspaceID != ws.ID || inv.RunID != wantRun || payload.RunID != wantRun ||
				payload.SessionID != wantSession || payload.ThreadID != intent.ThreadID {
				t.Fatalf("unexpected prompt scope: workspace=%q run=%q payload=%+v", inv.WorkspaceID, inv.RunID, payload)
			}
			if _, found, err := base.InspectThreadMessageIntent(ctx, intent); err != nil || found {
				t.Fatalf("denied intent persisted: found=%t err=%v", found, err)
			}
		})
	}
}

func TestUserPromptSubmitPayloadCarriesSurfaceIdentity(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-identity.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook identity")
	executor := &capturingScriptExecutor{}
	engine := promptScriptEngine(t, executor)
	service := application.NewThreadService(base).WithLifecycleHooks(engine)
	if _, err := service.Submit(ctx, application.SubmitThreadMessageRequest{
		Version:  domain.ThreadMessageProtocolVersion,
		ThreadID: domain.InitialThreadID(created.ID), Content: "thread surface",
		OperationKey: "prompt-hook-identity-key", RequestedBy: "cli_thread_operator"}); err != nil {
		t.Fatal(err)
	}
	if len(executor.invocations) != 1 {
		t.Fatalf("thread surface fired %d script hooks", len(executor.invocations))
	}
	var threadPayload struct {
		ThreadID  string `json:"thread_id"`
		SessionID string `json:"session_id"`
		Content   string `json:"content"`
	}
	if err := json.Unmarshal(executor.invocations[0].Payload, &threadPayload); err != nil {
		t.Fatal(err)
	}
	if threadPayload.ThreadID == "" || threadPayload.SessionID != "" ||
		threadPayload.Content != "thread surface" {
		t.Fatalf("thread payload identity is wrong: %#v", threadPayload)
	}

	executor2 := &capturingScriptExecutor{}
	engine2 := promptScriptEngine(t, executor2)
	submission := application.NewSessionMessageSubmissionService(base).WithLifecycleHooks(engine2)
	if _, err := submission.Submit(ctx, application.SubmitSessionMessageRequest{
		Version: domain.SessionMessageSubmissionProtocolVersion, SessionID: created.SessionID,
		Content: "session surface", OperationKey: "prompt-hook-identity-session-key",
		RequestedBy: "http_session_operator"}); err != nil {
		t.Fatal(err)
	}
	if len(executor2.invocations) != 1 {
		t.Fatalf("session surface fired %d script hooks", len(executor2.invocations))
	}
	var sessionPayload struct {
		ThreadID  string `json:"thread_id"`
		SessionID string `json:"session_id"`
		RunID     string `json:"run_id"`
	}
	if err := json.Unmarshal(executor2.invocations[0].Payload, &sessionPayload); err != nil {
		t.Fatal(err)
	}
	if sessionPayload.SessionID != created.SessionID || sessionPayload.RunID != created.ID ||
		sessionPayload.ThreadID != "" {
		t.Fatalf("session payload identity is wrong: %#v", sessionPayload)
	}
}

func TestThreadTurnFollowUpDuringActiveTurnFiresPromptBoundary(t *testing.T) {
	provider := &gatedThreadProvider{started: make(chan struct{}), release: make(chan struct{}),
		lifecycleProvider: lifecycleProvider{responses: []string{
			rootActionResponse(domain.RootActionFinish, "First complete", "complete", ""),
			rootActionResponse(domain.RootActionFinish, "Second complete", "complete", ""),
		}},
	}
	_, turns, request := threadControlFixture(t, provider)
	sink := &promptHookAuditSink{}
	turns = turns.WithLifecycleHooks(promptHookEngine(t, sink, hooks.ActionRecord))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := turns.Execute(ctx, request); done <- err }()
	awaitTurnSignal(t, provider.started)
	followUp := request
	followUp.Content, followUp.OperationKey = "Second message during active turn",
		"prompt-hook-followup-operation-0002"
	if _, err := turns.Execute(t.Context(), followUp); err != nil {
		t.Fatal(err)
	}
	close(provider.release)
	if err := awaitTurnResult(t, done); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, record := range sink.records {
		if record.Event == hooks.UserPromptSubmit {
			count++
		}
	}
	if count != 2 {
		t.Fatalf("follow-up during an active turn fired user_prompt_submit %d times", count)
	}
}

func TestThreadTurnUserPromptSubmitDenyLeavesNoIntentResidue(t *testing.T) {
	base := openPromptHookStore(t, "prompt-hook-residue.db")
	ctx := t.Context()
	created := promptHookRun(t, base, "prompt hook residue")
	provider := &lifecycleProvider{responses: []string{
		rootActionResponse(domain.RootActionFinish, "Delivery is ready.", "done", ""),
	}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffService(base, router, policy.NewDefaultChecker())
	deny := promptHookEngine(t, &promptHookAuditSink{}, hooks.ActionDeny)
	turns := application.NewThreadTurnService(base,
		application.NewRunLifecycleControlService(base), execution).WithLifecycleHooks(deny)
	denied := application.ExecuteThreadTurnRequest{
		Version:  domain.ThreadMessageProtocolVersion,
		ThreadID: domain.InitialThreadID(created.ID), Content: "Finish this turn.",
		OperationKey: "prompt-hook-residue-key", RequestedBy: "thread_turn_test_operator"}
	if _, err := turns.Execute(ctx, denied); apperror.CodeOf(err) != apperror.CodePolicyDenied {
		t.Fatalf("denied prompt submission err=%v", err)
	}
	// The same operation key must be immediately reusable: a stuck unsettled
	// intent would replay or reject instead of running the turn normally.
	sink := &promptHookAuditSink{}
	turns = turns.WithLifecycleHooks(promptHookEngine(t, sink, hooks.ActionRecord))
	confirmed, err := turns.Execute(ctx, denied)
	if err != nil || confirmed.Submission.Message.ID == "" || provider.calls != 1 {
		t.Fatalf("retry after denial did not run normally: message=%#v calls=%d err=%v",
			confirmed.Submission.Message, provider.calls, err)
	}
	if len(sink.records) != 1 || sink.records[0].Event != hooks.UserPromptSubmit {
		t.Fatalf("retry fired the boundary %#v", sink.records)
	}
}

func TestUserPromptSubmitCommittedReplaySurvivesPolicyChange(t *testing.T) {
	t.Run("thread_turn", func(t *testing.T) {
		base := openPromptHookStore(t, "replay-turn.db")
		created := promptHookRun(t, base, "prompt replay")
		provider := &lifecycleProvider{responses: []string{rootActionResponse(domain.RootActionFinish, "Ready", "done", "")}}
		router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
		router.RegisterProvider(provider)
		sink := &promptHookAuditSink{}
		turns := application.NewThreadTurnService(base, application.NewRunLifecycleControlService(base), application.NewRunExecutionHandoffService(base, router, policy.NewDefaultChecker())).WithLifecycleHooks(promptHookEngine(t, sink, hooks.ActionRecord))
		request := application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: domain.InitialThreadID(created.ID), Content: "Finish", OperationKey: "prompt-replay-turn-key", RequestedBy: "thread_turn_test_operator"}
		first, err := turns.Execute(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		turns.WithLifecycleHooks(promptHookEngine(t, sink, hooks.ActionDeny))
		replay, err := turns.Execute(t.Context(), request)
		if err != nil || !replay.Replayed || replay.Submission.Message.ID != first.Submission.Message.ID || provider.calls != 1 || len(sink.records) != 1 {
			t.Fatalf("committed replay changed: first=%+v replay=%+v calls=%d records=%d err=%v", first, replay, provider.calls, len(sink.records), err)
		}
	})
	t.Run("thread_submit", func(t *testing.T) {
		base := openPromptHookStore(t, "replay-thread.db")
		created := promptHookRun(t, base, "prompt replay")
		sink := &promptHookAuditSink{}
		service := application.NewThreadService(base).WithLifecycleHooks(promptHookEngine(t, sink, hooks.ActionRecord))
		request := application.SubmitThreadMessageRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: domain.InitialThreadID(created.ID), Content: "Finish", OperationKey: "prompt-replay-thread-key", RequestedBy: "cli_thread_operator"}
		first, err := service.Submit(t.Context(), request)
		if err != nil {
			t.Fatal(err)
		}
		service.WithLifecycleHooks(promptHookEngine(t, sink, hooks.ActionDeny))
		replay, err := service.Submit(t.Context(), request)
		if err != nil || !replay.Replayed || replay.Message.ID != first.Message.ID || len(sink.records) != 1 {
			t.Fatalf("committed replay changed: first=%+v replay=%+v records=%d err=%v", first, replay, len(sink.records), err)
		}
		request.Content = "different content"
		if _, err := service.Submit(t.Context(), request); apperror.CodeOf(err) != apperror.CodeConflict {
			t.Fatalf("replay changed content: %v", err)
		}
	})
	for _, chat := range []bool{false, true} {
		name := "session_submit"
		if chat {
			name = "session_chat"
		}
		t.Run(name, func(t *testing.T) {
			base := openPromptHookStore(t, "replay-session.db")
			created := promptHookRun(t, base, "prompt replay")
			sink := &promptHookAuditSink{}
			engine := promptHookEngine(t, sink, hooks.ActionRecord)
			service := application.NewSessionMessageSubmissionService(base).WithLifecycleHooks(engine)
			request := application.SubmitSessionMessageRequest{Version: domain.SessionMessageSubmissionProtocolVersion, SessionID: created.SessionID, Content: "Finish", OperationKey: "prompt-replay-session-key", RequestedBy: "session_operator"}
			first, err := service.Submit(t.Context(), request)
			if err != nil {
				t.Fatal(err)
			}
			deny := promptHookEngine(t, sink, hooks.ActionDeny)
			if chat {
				executor := application.NewSessionRunChatExecutor(base, nil, policy.NewDefaultChecker()).WithLifecycleHooks(deny)
				sess, err := base.GetSession(t.Context(), created.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				_, attached, err := executor.ExecuteSessionTurnWithOptions(t.Context(), sess, request.Content, session.RunChatOptions{OperationKey: request.OperationKey})
				if err != nil || !attached || len(sink.records) != 1 {
					t.Fatalf("chat replay records=%d attached=%t err=%v", len(sink.records), attached, err)
				}
			} else {
				service.WithLifecycleHooks(deny)
				replay, err := service.Submit(t.Context(), request)
				if err != nil || !replay.Replayed || replay.Message.ID != first.Message.ID || len(sink.records) != 1 {
					t.Fatalf("session replay changed: replay=%+v records=%d err=%v", replay, len(sink.records), err)
				}
				request.Content = "different content"
				if _, err := service.Submit(t.Context(), request); apperror.CodeOf(err) != apperror.CodeConflict {
					t.Fatalf("replay changed content: %v", err)
				}
			}
		})
	}
}

// A denied current-turn edit is editable again, not an uncertain delivery. An
// explicit retry after the policy changes still submits to the original target.
func TestPinnedCurrentCorrectionPolicyDenyThenExplicitRetry(t *testing.T) {
	ctx := t.Context()
	db := openPromptHookStore(t, "current-policy.db")
	run := promptHookRun(t, db, "correct the running task")
	run, err := application.NewRunService(db).Start(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	lease, err := db.AcquireRunExecutionLease(ctx, domain.AcquireRunExecutionLeaseRequest{RunID: run.ID, OwnerID: "tui-policy-test", TTL: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	turn, err := db.BeginSupervisorTurn(ctx, lease.Lease, "original input")
	if err != nil {
		t.Fatal(err)
	}
	audit := &promptHookAuditSink{}
	service := application.NewSessionMessageSubmissionService(db).WithLifecycleHooks(promptHookEngine(t, audit, hooks.ActionDeny))
	req := application.SubmitSessionMessageRequest{Version: domain.SessionMessageSubmissionProtocolVersion, SessionID: run.SessionID, OperationKey: "pinned-policy-correction", RequestedBy: "tui_operator", Content: "tests only", DeliveryMode: domain.OperatorSteeringCurrentTurn, CurrentTarget: &domain.CurrentSteeringTarget{ThreadID: domain.InitialThreadID(run.ID), RunID: run.ID, AttemptID: turn.Checkpoint.AttemptID}}
	_, err = service.Submit(ctx, req)
	if apperror.CodeOf(err) != apperror.CodePolicyDenied || !errors.Is(err, domain.ErrCurrentSteeringNotAccepted) {
		t.Fatalf("wrong refusal: %v", err)
	}
	if _, found, err := db.InspectOperatorSteeringOperation(ctx, run.SessionID, req.OperationKey); err != nil || found {
		t.Fatalf("rejected correction was persisted: %v %v", found, err)
	}
	service.WithLifecycleHooks(promptHookEngine(t, audit, hooks.ActionRecord))
	accepted, err := service.Submit(ctx, req)
	if err != nil || accepted.Replayed || accepted.Message.TargetAttemptID != turn.Checkpoint.AttemptID || len(audit.records) != 2 {
		t.Fatalf("wrong explicit retry: %+v (%v), hook executions %d", accepted, err, len(audit.records))
	}
}
