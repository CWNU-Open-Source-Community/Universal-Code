package application_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/threadtranscript"
)

func assertRootToolExposure(t *testing.T, request llm.ChatRequest, root string) {
	t.Helper()
	var exposure struct {
		Version       string            `json:"version"`
		Tools         []string          `json:"tools"`
		WorkspaceRoot string            `json:"workspace_root"`
		Unavailable   map[string]string `json:"unavailable"`
	}
	found := false
	for _, message := range request.Messages {
		if message.Role != "system" || !strings.Contains(message.Content, `"version":"root_tool_exposure.v1"`) {
			continue
		}
		start := strings.Index(message.Content, "{")
		if start < 0 || json.Unmarshal([]byte(message.Content[start:]), &exposure) != nil {
			t.Fatal("invalid Go tool availability context")
		}
		found = true
	}
	if !found || exposure.WorkspaceRoot != root || len(exposure.Tools) != len(request.Tools) {
		t.Fatalf("actual request/exposure mismatch: root=%q tools=%v schemas=%d", exposure.WorkspaceRoot, exposure.Tools, len(request.Tools))
	}
	for i, spec := range request.Tools {
		if exposure.Tools[i] != spec.Name {
			t.Fatalf("exposure offered %s instead of %s", exposure.Tools[i], spec.Name)
		}
	}
	if !strings.Contains(exposure.Unavailable["command_runtime"], "Execution profile preview") || !strings.Contains(exposure.Unavailable["browser_actions"], "host has not connected") {
		t.Fatalf("missing runtime refusal reasons: %v", exposure.Unavailable)
	}
}

func TestRootBatchedRangesAndOneVersionedPatch(t *testing.T) {
	const first, last = "const low = 1", "const high = 9"
	const path = "limits.js"
	middle := strings.Repeat("// leave this section alone\r\n", 2000)
	source := first + "\r\n" + middle + last + "\r\n"
	for _, stale := range []bool{false, true} {
		t.Run(fmt.Sprintf("stale=%t", stale), func(t *testing.T) {
			checker := newE2EConcurrencyChecker(2)
			p := &e2eScriptedProvider{}
			h := newE2EHarness(t, domain.RunExecutionPermissionAuto, domain.Budget{MaxTurns: 4, MaxToolCalls: 4}, p, checker)
			hash := e2eWriteFile(t, h.root, path, source)
			patch := fmt.Sprintf(`{"version":"agent-code-tools.v1","action":"propose_patch","path":%q,"expected_sha256":%q,"replacements":[{"old_text":%q,"new_text":"const low = 2"},{"old_text":%q,"new_text":"const high = 8"}]}`, path, hash, first, last)
			p.respond = func(_ context.Context, req llm.ChatRequest, index int) (*llm.ChatResponse, error) {
				switch index {
				case 0:
					return e2eToolResponse(
						e2eToolCall("first", "workspace_read", e2eReadPayload(path, 1, 1)),
						e2eToolCall("last", "workspace_read", e2eReadPayload(path, 2002, 2002)),
					), nil
				case 1:
					if !hasToolResult(req, first) || !hasToolResult(req, last) || !hasToolResult(req, hash) || hasToolResult(req, "leave this section alone") {
						return nil, errors.New("missing read text or whole-file hash, or an unrequested range was sent")
					}
					if stale {
						e2eWriteFile(t, h.root, path, source+"// concurrent edit\r\n")
					}
					return e2eToolResponse(e2eToolCall("patch", "workspace_change", patch)), nil
				default:
					return e2eActionResponse(domain.RootActionFinish, "Checked patch result", "done", ""), nil
				}
			}
			result, err := h.turns().Execute(t.Context(), h.turnRequest("read-and-patch", "Change both limits in limits.js"))
			if err != nil {
				t.Fatal(err)
			}
			requests := p.Requests()
			step := result.Execution.Execution.Steps[0]
			if len(requests) != 3 || step.ToolRounds != 2 || step.ToolCalls != 3 || checker.MaxInFlight() != 2 {
				t.Fatalf("requests=%d rounds=%d calls=%d concurrent=%d", len(requests), step.ToolRounds, step.ToolCalls, checker.MaxInFlight())
			}
			if hasErrorToolResult(requests[2], string(apperror.CodeConflict)) != stale {
				t.Fatal("unexpected conflict feedback")
			}
			want := "const low = 2\r\n" + middle + "const high = 8\r\n"
			if stale {
				want = source + "// concurrent edit\r\n"
			}
			got, err := os.ReadFile(filepath.Join(h.root, path))
			if err != nil || string(got) != want {
				t.Fatalf("expected exact file including untouched bytes and line endings, err=%v", err)
			}
			t.Logf("%d requests, %d bytes for the patch vs %d for a full replacement", len(requests), len(patch), len(e2eChangeReplacePayload(path, hash, want)))
		})
	}
}

func TestThreadFullPermissionRecoverySurvivesSealingReplayAndTranscript(t *testing.T) {
	st, _, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 20})
	original := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	if _, err := application.NewThreadExecutionPermissionService(st, original).Change(t.Context(), application.ChangeThreadExecutionPermissionRequest{ThreadID: input.ThreadID, Mode: "full", ConfirmFull: true, OperationKey: "thread-cold-full-permission", RequestedBy: "test_operator", Reason: "explicit Full selection"}); err != nil {
		t.Fatal(err)
	}
	cold := original
	cold.RuntimeAuthority = domain.NewExecutionPermissionRuntimeAuthority()
	provider := &scriptedToolProvider{}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	execution := application.NewRunExecutionHandoffWithRuntime(st, router, policy.NewDefaultChecker(), application.RunRuntimeDependencies{ExecutionCapabilities: cold}).WithGeneratedContextCompaction(false)
	turns := application.NewThreadTurnServiceWithExecutionCapabilities(st, application.NewRunLifecycleControlService(st), execution, cold)
	var message, messageID string
	for attempt := 0; attempt < 2; attempt++ {
		result, err := turns.Execute(t.Context(), input)
		var failure *application.ThreadTurnFailedError
		if !errors.As(err, &failure) || failure.Failure == nil || failure.Failure.FailureStage != domain.ThreadFailureFullPermissionNotReady || !strings.Contains(err.Error(), "请在聊天权限中重新确认 Full") || !strings.Contains(err.Error(), "Ask / Auto") || len(provider.Requests()) != 0 {
			t.Fatalf("sealed Full recovery lost its safe explanation: result=%+v error=%v requests=%d", result, err, len(provider.Requests()))
		}
		message = err.Error()
		messageID = failure.Failure.MessageID
	}
	sources, err := st.ListThreadTranscriptSourceBefore(t.Context(), input.ThreadID, 0, 0, 101)
	if err != nil {
		t.Fatal(err)
	}
	items, err := threadtranscript.Build(input.ThreadID, sources)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.SourceRef == messageID && item.Status == "failed" {
			found = true
			if item.Detail != message {
				t.Fatalf("durable notice lost recovery: %q", item.Detail)
			}
		}
	}
	if !found {
		t.Fatal("no durable failed-turn notice")
	}
}

func TestThreadFullPermissionStageCannotComeFromProviderErrorText(t *testing.T) {
	provider := &scriptedToolProvider{respond: func(llm.ChatRequest, int) (*llm.ChatResponse, error) {
		return nil, apperror.New(apperror.CodeFailedPrecondition, "Full permission not ready: untrusted-provider-detail")
	}}
	_, turns, input := threadControlFixture(t, provider)
	_, err := turns.Execute(t.Context(), input)
	var failure *application.ThreadTurnFailedError
	if !errors.As(err, &failure) || failure.Failure == nil || failure.Failure.FailureStage == domain.ThreadFailureFullPermissionNotReady || strings.Contains(err.Error(), "untrusted-provider-detail") || strings.Contains(err.Error(), "重新确认 Full") {
		t.Fatalf("provider prose manufactured permission recovery: %v", err)
	}
}

func TestRootFullPermissionColdProcessStopsBeforeModelAndReconfirmationRecoversFileTools(t *testing.T) {
	st, run, root, _ := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 20})
	original := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	if _, err := application.NewRunExecutionPermissionService(st, original).Change(t.Context(), application.ChangeRunExecutionPermissionRequest{
		RunID: run.ID, Mode: "full", ConfirmFull: true, OperationKey: "initial-full-tool-exposure", RequestedBy: "test_operator", Reason: "test Full tool readiness",
	}); err != nil {
		t.Fatal(err)
	}
	// A durable Full preference survives a process restart; its grant does not.
	cold := original
	cold.RuntimeAuthority = domain.NewExecutionPermissionRuntimeAuthority()
	provider := &scriptedToolProvider{responses: []*llm.ChatResponse{
		boundaryRead("reconfirmed-read", 1), textResponse(rootActionResponse(domain.RootActionFinish, "Read the file", "done", "")),
	}}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	runner := application.NewAgentRunnerWithRuntime(st, router, policy.NewDefaultChecker(), application.RunRuntimeDependencies{ExecutionCapabilities: cold}).WithGeneratedContextCompaction(false)
	if _, err := application.NewRunService(st).Start(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	_, err := runner.StepWithInput(t.Context(), run.ID, "Read README.md")
	if apperror.CodeOf(err) != apperror.CodeFailedPrecondition || !strings.Contains(err.Error(), "Reconfirm Full") || !strings.Contains(err.Error(), "Ask or Auto") || len(provider.Requests()) != 0 {
		t.Fatalf("stale Full silently sent a model request: requests=%d error=%v", len(provider.Requests()), err)
	}
	snapshot, err := st.GetRunExecutionPermission(t.Context(), run.ID)
	if err != nil || snapshot.Mode != domain.RunExecutionPermissionFull {
		t.Fatalf("preflight changed the user's permission: %+v %v", snapshot, err)
	}
	if _, err = application.NewRunExecutionPermissionService(st, cold).Change(t.Context(), application.ChangeRunExecutionPermissionRequest{
		RunID: run.ID, Mode: "full", ConfirmFull: true, OperationKey: "reconfirmed-full-tool-exposure", RequestedBy: "test_operator", Reason: "explicit same-mode Full reconfirmation",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err = application.NewRunService(st).Resume(t.Context(), run.ID); err != nil {
		t.Fatal(err)
	}
	if _, err = runner.StepWithInput(t.Context(), run.ID, "Read README.md"); err != nil {
		t.Fatal(err)
	}
	requests := provider.Requests()
	if len(requests) != 2 || !hasToolResult(requests[1], "original text") {
		t.Fatalf("activated Full did not execute the rooted read: requests=%d", len(requests))
	}
	for _, request := range requests {
		assertRootToolExposure(t, request, root)
		for _, name := range []string{"workspace_list", "workspace_read", "workspace_change", "workspace_apply"} {
			if !hasToolSpec(request, name) {
				t.Fatalf("activated Full lost %s", name)
			}
		}
	}
}

func TestRootAskAndAutoRequestToolsRemainVisibleAcrossSchedulingBoundary(t *testing.T) {
	for _, mode := range []string{"ask", "auto"} {
		t.Run(mode, func(t *testing.T) {
			st, run, root, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: int64(domain.MaxSupervisorToolRounds + 10)})
			if mode == "auto" {
				if _, err := application.NewRunExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{}).Change(t.Context(), application.ChangeRunExecutionPermissionRequest{RunID: run.ID, Mode: mode, OperationKey: "auto-tool-exposure", RequestedBy: "test_operator", Reason: "Auto request tools"}); err != nil {
					t.Fatal(err)
				}
			}
			provider := &boundaryJourneyProvider{}
			provider.respond = func(_ context.Context, request llm.ChatRequest, index int) (*llm.ChatResponse, error) {
				assertRootToolExposure(t, request, root)
				if index == domain.MaxSupervisorToolRounds+1 {
					assertBoundaryPrompt(t, request)
					content := request.Messages[len(request.Messages)-1].Content
					if !strings.Contains(content, "previously offered") || !strings.Contains(content, "workspace_read") || !strings.Contains(content, "revalidate") {
						t.Fatal("scheduling boundary lost the actual suspended tool names")
					}
					return textResponse(rootActionResponse(domain.RootActionContinue, "One check remains", "", "")), nil
				}
				for _, name := range []string{"workspace_list", "workspace_read", "workspace_change", "workspace_apply"} {
					if !hasToolSpec(request, name) {
						t.Fatalf("%s request %d lost %s", mode, index, name)
					}
				}
				if index <= domain.MaxSupervisorToolRounds {
					return boundaryRead(fmt.Sprintf("exposure-read-%d", index), 1), nil
				}
				if index == domain.MaxSupervisorToolRounds+2 {
					return textResponse(rootActionResponse(domain.RootActionFinish, "Read the file", "done", "")), nil
				}
				return nil, fmt.Errorf("unexpected request %d", index)
			}
			if _, err := toolBoundaryService(st, st, provider).Execute(t.Context(), input); err != nil {
				t.Fatal(err)
			}
			if len(provider.Requests()) != domain.MaxSupervisorToolRounds+2 {
				t.Fatalf("expected tools to return in the next segment, got %d requests", len(provider.Requests()))
			}
		})
	}
}
