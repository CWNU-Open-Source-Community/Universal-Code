package application_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Exercise the actual streaming decoder, supervisor, checked file gateway and
// SQLite receipts. No incomplete payload may reach disk or the next prompt.
func TestFlashFileOutputRecovery(t *testing.T) {
	for _, repeat := range []bool{false, true} {
		t.Run(fmt.Sprintf("repeat-%t", repeat), func(t *testing.T) {
			ctx := t.Context()
			const model = "deepseek-flash"
			st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 100, MaxToolCalls: 100}, "deepseek/"+model, nil)
			input.Content = "Create demo.html and replace placeholder with final."
			target := filepath.Join(root, "demo.html")
			// A valid first write can still overflow the next provider result:
			// the JSON-escaped diff is larger than the HTML itself.
			element := "<path d='M0 0 L80 100 Z' fill='gray'/>"
			if repeat {
				element = "<text>中文长文件测试行!</text>"
			}
			initial := "<html><title>placeholder</title><svg>" + strings.Repeat(element, 1500) + "</svg></html>"
			final := strings.Replace(initial, "placeholder", "final", 1)
			var requests atomic.Int32
			fake := kimiSupervisorTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				var req struct {
					MaxTokens int    `json:"max_tokens"`
					Model     string `json:"model"`
					Thinking  struct {
						Type string `json:"type"`
					} `json:"thinking"`
				}
				if err := json.Unmarshal(raw, &req); err != nil {
					return nil, err
				}
				if req.Model != model || req.Thinking.Type != "disabled" || req.MaxTokens != 393216 {
					t.Errorf("unexpected wire model=%s thinking=%s limit=%d", req.Model, req.Thinking.Type, req.MaxTokens)
				}
				n := int(requests.Add(1))
				if n > 4 || (repeat && n > 3) {
					return nil, fmt.Errorf("unexpected extra request")
				}
				if bytes.Contains(raw, []byte("discard-this-payload")) {
					t.Error("truncated file arguments reentered prompt")
				}
				if n == 2 && (!bytes.Contains(raw, []byte("diff_omitted")) || !bytes.Contains(raw, []byte(fileedit.HashText(initial)))) {
					t.Error("missing compact file receipt or proposed hash in the next request")
				}
				if n == 3 {
					if !bytes.Contains(raw, []byte("The last response reached its output limit")) {
						t.Error("no replanning instruction")
					}
					if got, err := os.ReadFile(target); err != nil || string(got) != initial {
						t.Errorf("incomplete change on disk (%d bytes): %v", len(got), err)
					}
				}
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "text/event-stream")
				event := func(m map[string]any) { boundaryAnthropicEvent(w, m) }
				event(map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg-%d", n), "model": model, "usage": map[string]any{"input_tokens": 320, "output_tokens": 0}}})
				reason, amount := "tool_use", 110
				if n == 4 {
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
					event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": rootActionResponse(domain.RootActionFinish, "Created demo.html and replaced the placeholder.", "", "")}})
					reason = "end_turn"
				} else {
					name := "workspace_change"
					args := fmt.Sprintf(`{"version":"agent-code-tools.v1","action":"create","path":"demo.html","expected_sha256":"missing","content":%q}`, initial)
					if n == 1 {
						amount = 20480
					} else if n == 2 || (repeat && n == 3) {
						args = `{"version":"agent-code-tools.v1","action":"propose_patch","path":"demo.html","replacements":[{"old_text":"placeholder","new_text":"` + strings.Repeat("discard-this-payload", 1600)
						reason = "max_tokens"
						amount = 8192
					} else if n == 3 {
						args = fmt.Sprintf(`{"version":"agent-code-tools.v1","action":"propose_patch","path":"demo.html","expected_sha256":%q,"replacements":[{"old_text":"placeholder","new_text":"final","expected_occurrences":1}]}`, fileedit.HashText(initial))
					}
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "id": fmt.Sprintf("t%d", n), "name": name, "input": map[string]any{}}})
					fragments := []rune(args)
					for pos := 0; pos < len(fragments); pos += 127 {
						event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": string(fragments[pos:min(pos+127, len(fragments))])}})
					}
				}
				event(map[string]any{"type": "content_block_stop", "index": 0})
				event(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": reason}, "usage": map[string]any{"output_tokens": amount}})
				event(map[string]any{"type": "message_stop"})
				return w.Result(), nil
			})
			service := flashStreamThreadService(t, st, run, fake, true)
			_, turnErr := service.Execute(ctx, input)
			thread, err := st.GetThread(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			current, err := st.GetRun(ctx, thread.LastRunID)
			if err != nil {
				t.Fatal(err)
			}
			rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, current.ID, 0, 24)
			if err != nil {
				t.Fatal(err)
			}
			// Pages are newest-first. Check the original create, even if the
			// later patch has a larger diff that was omitted by the gateway.
			if len(rounds) == 0 || len(rounds[len(rounds)-1].Calls) != 1 {
				t.Fatal("missing initial file creation")
			}
			created := rounds[len(rounds)-1].Calls[0]
			if len(created.ResultJSON) <= llm.MaxProviderToolResultSize || !strings.Contains(created.ResultJSON, fileedit.HashText(initial)) {
				t.Fatal("expected the full oversized tool result in the durable record")
			}
			got, fileErr := os.ReadFile(target)
			failure, found, err := st.GetLatestThreadTurnFailure(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			if repeat {
				if turnErr == nil || !found || failure.FailureStage != domain.ThreadFailureOutputLimit || requests.Load() != 3 || len(rounds) != 1 || string(current.Status) != "paused" || fileErr != nil || string(got) != initial {
					t.Fatalf("expected one bounded retry, requests=%d rounds=%d status=%s stage=%q fileBytes=%d fileErr=%v turnErr=%v", requests.Load(), len(rounds), current.Status, failure.FailureStage, got, fileErr, turnErr)
				}
			} else if turnErr != nil || found || len(rounds) != 2 || requests.Load() != 4 || fileErr != nil || string(got) != final {
				t.Fatalf("recovery failed, requests=%d rounds=%d status=%s stage=%q fileBytes=%d fileErr=%v turnErr=%v", requests.Load(), len(rounds), current.Status, failure.FailureStage, got, fileErr, turnErr)
			}
		})
	}
}

// The real Messages adapter sends every request to the in-memory transport.
// Activate only the test run's isolated workspace, with its normal gateway.
func flashStreamThreadService(t *testing.T, st *store.SQLiteStore, run domain.Run, fake kimiSupervisorTransport, disableThinking bool) *application.ThreadTurnService {
	t.Helper()
	return flashStreamThreadWithHandoff(t, st, st, run, fake, disableThinking)
}

func flashStreamThreadWithHandoff(t *testing.T, st *store.SQLiteStore, handoffStore application.RunExecutionHandoffStore, run domain.Run, fake kimiSupervisorTransport, disableThinking bool) *application.ThreadTurnService {
	t.Helper()
	const model = "deepseek-flash"
	ctx := t.Context()
	runtimeAuthority := domain.NewExecutionPermissionRuntimeAuthority()
	caps := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: runtimeAuthority}
	selected, err := application.NewRunExecutionPermissionService(st, caps).Change(ctx, application.ChangeRunExecutionPermissionRequest{
		RunID: run.ID, Mode: string(domain.RunExecutionPermissionFull), OperationKey: "test-output-recovery-full", RequestedBy: "test_operator", Reason: "allow checked changes in the isolated test workspace", ConfirmFull: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, live := caps.FullAccessGeneration(selected.Permission); !live {
		if _, err := runtimeAuthority.ActivateRunFullAccess(selected.Permission); err != nil {
			t.Fatal(err)
		}
	}
	provider, err := llm.NewAnthropicCompatibleProvider(llm.AnthropicCompatibleConfig{Name: "deepseek", BaseURL: "https://api.deepseek.com/anthropic", APIKey: "fixture-only", DefaultModel: model, DisableThinking: disableThinking, HTTPClient: &http.Client{Transport: fake}})
	if err != nil {
		t.Fatal(err)
	}
	ref := llm.ModelRef{Provider: "deepseek", Model: model}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	profile, err := router.HarnessProfile(ref)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := router.SetHarnessQualification(ref, llm.HarnessQualification{ProtocolVersion: llm.ModelHarnessProtocolVersion, BindingDigest: profile.BindingDigest, ToolCallsQualified: true, ToolResultsQualified: true, StrictJSONQualified: true, StreamingQualified: true, QualifiedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	handoff := application.NewRunExecutionHandoffService(handoffStore, router, policy.NewDefaultChecker()).WithExecutionPermissionCapabilities(caps).WithGeneratedContextCompaction(false)
	service := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st), handoff).WithExecutionPermissionRuntimeAuthority(runtimeAuthority)
	return service
}
