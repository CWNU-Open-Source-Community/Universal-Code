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
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
)

// The model can emit tens of thousands of tiny private deltas before the
// first public item. Verify the actual task gateway, disk and saved reason.
func TestThreadStreamFailureStageAndLongFile(t *testing.T) {
	const model = "deepseek-flash"
	const preamble = `{"version":"agent-code-tools.v1","action":"create","path":"demo.html","expected_sha256":"missing","content":"`
	for _, tc := range []struct {
		name, stage string
		charged     bool
	}{
		{"fragmented", "", true},
		{"payment-after-write", domain.ThreadFailurePaymentRequired, false},
		{"malformed", domain.ThreadFailureInvalidModelResponse, false},
		{"oversized", domain.ThreadFailureReplayLimit, false},
		{"private-only", domain.ThreadFailureOutputLimit, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 10, MaxToolCalls: 10}, "deepseek/"+model, nil)
			input.Content = "Create demo.html with an inline SVG in this workspace."
			target := filepath.Join(root, "demo.html")
			const row = "<g>图</g>"
			const nRows = 6000
			html := "<html><svg>" + strings.Repeat(row, nRows) + "</svg></html>"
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

			var requests atomic.Int32
			fake := kimiSupervisorTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				n := requests.Add(1)
				if n > 2 || (n > 1 && tc.stage != "" && tc.stage != domain.ThreadFailurePaymentRequired) {
					return nil, fmt.Errorf("unexpected inference after failure")
				}
				if n == 2 && (!bytes.Contains(raw, []byte(fileedit.HashText(html))) || !bytes.Contains(raw, []byte("synthetic-private"))) {
					t.Error("missing file receipt or bound private replay")
				}
				w := httptest.NewRecorder()
				if n == 2 && tc.stage == domain.ThreadFailurePaymentRequired {
					w.Header().Set("Retry-After", "1")
					w.WriteHeader(http.StatusPaymentRequired)
					_, _ = io.WriteString(w, "private-invalid")
					return w.Result(), nil
				}
				w.Header().Set("Content-Type", "text/event-stream")
				send := func(data string) { _, _ = io.WriteString(w, "data: "+data+"\n\n") }
				send(fmt.Sprintf(`{"type":"message_start","message":{"id":"msg-%d","model":"deepseek-flash","usage":{"input_tokens":10,"output_tokens":0}}}`, n))
				if n == 2 {
					send(`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`)
					send(fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":%q}}`, rootActionResponse(domain.RootActionFinish, "Created demo.html.", "", "")))
					send(`{"type":"content_block_stop","index":0}`)
					send(`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":30}}`)
					send(`{"type":"message_stop"}`)
					return w.Result(), nil
				}
				send(`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"synthetic-private"}}`)
				switch tc.name {
				case "malformed":
					send(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"private-invalid"}}`)
					return w.Result(), nil
				case "oversized":
					delta := `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"` + strings.Repeat("x", 65536) + `"}}`
					for range 16 {
						send(delta)
					}
					return w.Result(), nil
				}
				for range 25000 {
					send(`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"字"}}`)
				}
				send(`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"test-private-signature"}}`)
				send(`{"type":"content_block_stop","index":0}`)
				if tc.name == "private-only" {
					send(`{"type":"message_delta","delta":{"stop_reason":"max_tokens"},"usage":{"output_tokens":25000}}`)
				} else {
					send(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call","name":"workspace_change","input":{}}}`)
					delta := func(v string) string {
						return fmt.Sprintf(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":%q}}`, v)
					}
					send(delta(preamble + "<html><svg>"))
					a, b, c := delta("<g>"), delta("图"), delta("</g>")
					for range nRows {
						send(a)
						send(b)
						send(c)
					}
					send(delta(`</svg></html>"}`))
					send(`{"type":"content_block_stop","index":1}`)
					send(`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":44000}}`)
				}
				send(`{"type":"message_stop"}`)
				return w.Result(), nil
			})
			provider, err := llm.NewAnthropicCompatibleProvider(llm.AnthropicCompatibleConfig{Name: "deepseek", BaseURL: "https://api.deepseek.com/anthropic", APIKey: "fixture-only", DefaultModel: model, HTTPClient: &http.Client{Transport: fake}})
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
			handoff := application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithExecutionPermissionCapabilities(caps).WithGeneratedContextCompaction(false)
			service := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st), handoff).WithExecutionPermissionRuntimeAuthority(runtimeAuthority)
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

			failure, found, err := st.GetLatestThreadTurnFailure(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			got, fileErr := os.ReadFile(target)
			if tc.stage == "" {
				if turnErr != nil || found || len(rounds) != 1 || requests.Load() != 2 || fileErr != nil || string(got) != html {
					t.Fatalf("long turn status=%s stage=%q requests=%d rounds=%d fileBytes=%d error=%v", current.Status, failure.FailureStage, requests.Load(), len(rounds), len(got), turnErr)
				}
			} else if tc.stage == domain.ThreadFailurePaymentRequired {
				if turnErr == nil || !strings.Contains(turnErr.Error(), "HTTP 402") || !found ||
					failure.FailureStage != tc.stage || len(rounds) != 1 || requests.Load() != 2 || fileErr != nil || string(got) != html {
					t.Fatalf("payment stage=%q requests=%d rounds=%d fileBytes=%d err=%v", failure.FailureStage, requests.Load(), len(rounds), len(got), turnErr)
				}
			} else if turnErr == nil || !found || failure.FailureStage != tc.stage || len(rounds) != 0 || requests.Load() != 1 || !os.IsNotExist(fileErr) {
				t.Fatalf("failed turn status=%s stage=%q found=%t requests=%d rounds=%d fileErr=%v err=%v", current.Status, failure.FailureStage, found, requests.Load(), len(rounds), fileErr, turnErr)
			}
			history, err := st.ListRunEvents(ctx, current.ID)
			if err != nil {
				t.Fatal(err)
			}
			failed := 0
			for _, e := range history {
				if strings.Contains(e.PayloadJSON, "synthetic-private") || strings.Contains(e.PayloadJSON, "private-invalid") || strings.Contains(e.PayloadJSON, "test-private-signature") {
					t.Fatal("private model input in run event")
				}
				if e.Type != events.ModelFailedEvent {
					continue
				}
				failed++
				var p struct {
					Unknown bool      `json:"usage_unknown"`
					Usage   llm.Usage `json:"usage"`
				}
				if err := json.Unmarshal([]byte(e.PayloadJSON), &p); err != nil || p.Unknown == tc.charged || tc.charged && p.Usage.OutputTokens != 25000 {
					t.Fatalf("incorrect accounting for failure: known=%t tokens=%d", !p.Unknown, p.Usage.OutputTokens)
				}
			}
			if tc.stage != "" && failed != 1 {
				t.Fatalf("model failure event count=%d", failed)
			}
		})
	}
}
