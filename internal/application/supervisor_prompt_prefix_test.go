package application_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/projectconfig"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestSupervisorRequestKeepsPrefixAcrossMeteredToolRounds(t *testing.T) {
	st, _, _, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 3, MaxToolCalls: 4, MaxTokens: 3000})
	input.Content = "Read the example file and report the result."
	provider := &boundaryJourneyProvider{}
	provider.respond = func(_ context.Context, _ llm.ChatRequest, index int) (*llm.ChatResponse, error) {
		if index <= 2 {
			return boundaryRead(fmt.Sprintf("read-%d", index), 1), nil
		}
		return textResponse(rootActionResponse(domain.RootActionFinish, "Read the example file.", "", "")), nil
	}
	if _, err := toolBoundaryService(st, st, provider).Execute(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	requests := provider.Requests()
	if len(requests) != 3 {
		t.Fatalf("got %d model requests, want 3", len(requests))
	}
	for i, request := range requests {
		if request.MaxTokens != 3000-4*i {
			t.Fatalf("round %d: effective output limit %d", i, request.MaxTokens)
		}
		want := fmt.Sprintf("output limit of %d tokens", request.MaxTokens)
		firstCall, currentFacts, operator := -1, -1, -1
		for n, message := range request.Messages {
			if message.Role == "user" && strings.Contains(message.Content, input.Content) {
				operator = n
			}
			if len(message.ToolCalls) != 0 && firstCall == -1 {
				firstCall = n
			}
			if strings.Contains(message.Content, want) {
				currentFacts = n
			}
		}
		if operator < 0 || currentFacts <= operator || (i > 0 && (firstCall < 0 || currentFacts <= firstCall)) {
			t.Fatalf("round %d: current allowance is missing from the current input or tool-result tail", i)
		}
		if i == 2 {
			previous := requests[i-1]
			if !reflect.DeepEqual(previous.Messages[:firstCall+1], request.Messages[:firstCall+1]) ||
				!reflect.DeepEqual(previous.Messages[firstCall+1].ToolResults, request.Messages[firstCall+1].ToolResults) {
				t.Fatal("rebuilding the tool request changed the prefix through the first native call or its result payload")
			}
			if !reflect.DeepEqual(previous.Tools, request.Tools) {
				t.Fatal("unchanged capabilities produced different tool schemas")
			}
		}
	}
}

type deepSeekReadWireRequest struct {
	System    json.RawMessage   `json:"system"`
	Tools     json.RawMessage   `json:"tools"`
	Messages  []json.RawMessage `json:"messages"`
	MaxTokens int               `json:"max_tokens"`
}

func newDeepSeekReadRouter(t *testing.T, reads, extra int32, rejected ...int32) (*llm.Router, chan deepSeekReadWireRequest) {
	t.Helper()
	return newDeepSeekToolRouter(t, reads, extra, nil, rejected...)
}

func newDeepSeekToolRouter(t *testing.T, reads, extra int32, override func(int32) (string, string), rejected ...int32) (*llm.Router, chan deepSeekReadWireRequest) {
	t.Helper()
	var calls atomic.Int32
	recorded := make(chan deepSeekReadWireRequest, reads+1+extra)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var wire deepSeekReadWireRequest
		if err := json.NewDecoder(r.Body).Decode(&wire); err != nil {
			t.Error(err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		n := calls.Add(1)
		if n > reads+1+extra {
			t.Error("unexpected extra model request")
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		recorded <- wire
		w.Header().Set("Content-Type", "text/event-stream")
		if n > reads {
			boundaryAnthropicText(w, rootActionResponse(domain.RootActionFinish, "Read both lines.", "", ""))
			boundaryAnthropicEvent(w, map[string]any{"type": "message_delta",
				"delta": map[string]any{"stop_reason": "end_turn"}, "usage": map[string]any{"output_tokens": 2}})
			boundaryAnthropicEvent(w, map[string]any{"type": "message_stop"})
			return
		}
		boundaryAnthropicEvent(w, map[string]any{"type": "message_start", "message": map[string]any{
			"id": fmt.Sprintf("message-%d", n), "model": "model", "usage": map[string]any{"input_tokens": 2}}})
		index := 0
		if n <= 2 {
			boundaryAnthropicEvent(w, map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
			boundaryAnthropicEvent(w, map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": "Checking the examples."}})
			boundaryAnthropicEvent(w, map[string]any{"type": "content_block_stop", "index": 0})
			index++
		}
		name := "workspace_read"
		args := fmt.Sprintf(`{"version":"agent-code-tools.v1","path":"README.md","start_line":%d,"end_line":%d}`, min(2, max(1, n-1)), min(2, max(1, n-1)))
		if override != nil {
			if tool, payload := override(n); tool != "" {
				name, args = tool, payload
			}
		}
		boundaryAnthropicEvent(w, map[string]any{"type": "content_block_start", "index": index,
			"content_block": map[string]any{"type": "tool_use", "id": fmt.Sprintf("read-%d", n), "name": name, "input": map[string]any{}}})
		if slices.Contains(rejected, n) {
			args = `{"version":"invalid-version","path":"rejected-only.md"}`
		}
		boundaryAnthropicEvent(w, map[string]any{"type": "content_block_delta", "index": index,
			"delta": map[string]any{"type": "input_json_delta", "partial_json": args}})
		boundaryAnthropicEvent(w, map[string]any{"type": "content_block_stop", "index": index})
		boundaryAnthropicEvent(w, map[string]any{"type": "message_delta",
			"delta": map[string]any{"stop_reason": "tool_use"}, "usage": map[string]any{"output_tokens": 2}})
		boundaryAnthropicEvent(w, map[string]any{"type": "message_stop"})
	}))
	t.Cleanup(server.Close)

	provider, err := llm.NewAnthropicCompatibleProvider(llm.AnthropicCompatibleConfig{
		Name: "deepseek", BaseURL: server.URL, APIKey: "fixture-only", DefaultModel: "model",
	})
	if err != nil {
		t.Fatal(err)
	}
	ref := llm.ModelRef{Provider: provider.Name(), Model: "model"}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	profile, err := router.HarnessProfile(ref)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if err := router.SetHarnessQualification(ref, llm.HarnessQualification{
		ProtocolVersion: llm.ModelHarnessProtocolVersion, BindingDigest: profile.BindingDigest,
		ToolCallsQualified: true, ToolResultsQualified: true, StrictJSONQualified: true, StreamingQualified: true,
		QualifiedAt: now, ExpiresAt: now.Add(time.Hour),
	}); err != nil {
		t.Fatal(err)
	}
	return router, recorded
}

func TestSupervisorDeepSeekMessagesKeepsNativeReadsAcrossTurns(t *testing.T) {
	project := &projectconfig.Effective{Protocol: projectconfig.ProtocolVersion, TestCommandID: "test.go"}
	st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 4, MaxToolCalls: 4}, "deepseek/model", project)
	input.Content = "Read the first two lines of the example."
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("first line\nsecond line\n"), 0600); err != nil {
		t.Fatal(err)
	}

	router, recorded := newDeepSeekReadRouter(t, 3, 1)
	newService := func() *application.ThreadTurnService {
		return application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st),
			application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithGeneratedContextCompaction(false))
	}
	service := newService()
	if _, err := service.Execute(t.Context(), input); err != nil {
		t.Fatal(err)
	}
	if got := len(recorded); got != 4 {
		t.Fatalf("got %d Messages requests, want 4", got)
	}
	previous := <-recorded
	if !bytes.Contains(previous.System, []byte("Pinned project action preferences")) {
		t.Fatal("the request did not include the pinned project test guidance")
	}
	for round := 2; round <= 4; round++ {
		current := <-recorded
		if previous.MaxTokens != current.MaxTokens || !bytes.Equal(previous.System, current.System) || !bytes.Equal(previous.Tools, current.Tools) {
			t.Fatalf("round %d changed the fixed cap, instructions or unchanged tool schemas", round)
		}
		if len(current.Messages) != len(previous.Messages)+2 || !reflect.DeepEqual(previous.Messages, current.Messages[:len(previous.Messages)]) {
			t.Fatalf("round %d changed the previous Messages request prefix (%d then %d messages)", round, len(previous.Messages), len(current.Messages))
		}
		if round == 2 && !bytes.Contains(current.Messages[len(current.Messages)-2], []byte("Checking the examples.")) {
			t.Fatal("lost the public assistant preface before the native read")
		}
		if round == 3 && !bytes.Contains(current.Messages[len(current.Messages)-1], []byte("Execution feedback from the completed tool ledger")) {
			t.Fatal("expected the second read to carry the repeated-read advisory")
		}
		line := []string{"first line", "first line", "second line"}[round-2]
		if !bytes.Contains(current.Messages[len(current.Messages)-2], []byte(`"tool_use"`)) ||
			!bytes.Contains(current.Messages[len(current.Messages)-1], []byte(`"tool_result"`)) ||
			!bytes.Contains(current.Messages[len(current.Messages)-1], []byte(line)) {
			t.Fatalf("round %d did not append the native tool call and result", round)
		}
		previous = current
	}
	followup := input
	followup.OperationKey = "native-prefix-followup-0001"
	followup.Content = "What did the first line say?"
	if _, err := newService().Execute(t.Context(), followup); err != nil {
		t.Fatal(err)
	}
	if len(recorded) != 1 {
		t.Fatalf("expected one follow-up request, got %d", len(recorded))
	}
	current := <-recorded
	if !bytes.Equal(previous.System, current.System) || !bytes.Equal(previous.Tools, current.Tools) ||
		len(current.Messages) != len(previous.Messages)+2 || !reflect.DeepEqual(previous.Messages, current.Messages[:len(previous.Messages)]) {
		t.Fatalf("follow-up rewrote the native prefix (%d then %d messages)", len(previous.Messages), len(current.Messages))
	}
	if !bytes.Contains(current.Messages[len(current.Messages)-1], []byte(followup.Content)) {
		t.Fatal("the new user instruction must follow the historical tool pairs")
	}
	rounds, err := st.ListRunSupervisorToolRoundsPage(t.Context(), run.ID, 0, 8)
	if err != nil || len(rounds) != 3 {
		t.Fatalf("historical calls must not re-execute: rounds=%d err=%v", len(rounds), err)
	}
	if !strings.Contains(rounds[0].Calls[0].ResultJSON, `"root_fingerprint"`) {
		t.Fatal("historical workspace receipt was changed")
	}
}

func TestSupervisorDeepSeekPreservesOnlySettledPairsAfterCorrections(t *testing.T) {
	const rounds = domain.MaxSupervisorToolRounds + 1
	st, _, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 3, MaxToolCalls: 64}, "deepseek/model", nil)
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("first line\nsecond line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	router, wire := newDeepSeekReadRouter(t, rounds, 0, 8, 11)
	service := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st),
		application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithGeneratedContextCompaction(false))
	result, err := service.Execute(t.Context(), input)
	if err != nil {
		t.Fatalf("failed after %d requests: %v", len(wire), err)
	}
	step := result.Execution.Execution.Steps[0]
	if len(wire) != rounds+1 || step.ModelAttempts != rounds+1 || step.ToolCalls != rounds-2 || step.ToolRounds != rounds-2 || step.Turn != 2 {
		t.Fatalf("requests=%d attempts=%d tools=%d rounds=%d turns=%d", len(wire), step.ModelAttempts, step.ToolCalls, step.ToolRounds, step.Turn)
	}
	var previous deepSeekReadWireRequest
	for n := 1; n <= rounds+1; n++ {
		current := <-wire
		if n > domain.MaxSupervisorToolRounds {
			if len(current.Tools) == 0 || !bytes.Equal(previous.Tools, current.Tools) || !bytes.Equal(previous.System, current.System) ||
				len(current.Messages) != len(previous.Messages)+2 || !reflect.DeepEqual(previous.Messages, current.Messages[:len(previous.Messages)]) {
				t.Fatalf("request %d lost the settled prefix after corrected rejections", n)
			}
			for _, message := range current.Messages {
				if bytes.Contains(message, []byte("rejected-only.md")) || bytes.Contains(message, []byte("tool_feedback")) {
					t.Fatal("rejected content appeared in the next segment")
				}
			}
		}
		previous = current
	}
}

func TestSupervisorDeepSeekWorkBoardAcrossSegments(t *testing.T) {
	for _, scenario := range []string{"owned", "external", "permission", "rejected", "external-rejected"} {
		t.Run(scenario, func(t *testing.T) {
			const boundary = domain.MaxSupervisorToolRounds
			ctx := t.Context()
			st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 4, MaxToolCalls: 96}, "deepseek/model", nil)
			input.Content = "Track the example check, inspect the lines and report."
			if err := os.WriteFile(filepath.Join(root, "README.md"), []byte(strings.Repeat("a sample line\n", 64)), 0600); err != nil {
				t.Fatal(err)
			}
			total := 2 * boundary
			rejected := strings.HasSuffix(scenario, "rejected")
			if rejected {
				total = boundary + 4
			}
			if scenario == "owned" {
				total++
			}
			lookup := func() domain.WorkItem {
				items, err := st.ListWorkItems(ctx, domain.WorkItemFilter{RunID: run.ID})
				if err != nil || len(items) != 1 {
					t.Errorf("expected one durable work item, got %d: %v", len(items), err)
					return domain.WorkItem{}
				}
				return items[0]
			}
			router, wire := newDeepSeekToolRouter(t, int32(total), 0, func(n int32) (string, string) {
				switch n {
				case 1:
					return "work_item_create", `{"title":"Verify examples","priority":"high"}`
				case 2:
					return "work_item_transition", fmt.Sprintf(`{"work_item_id":%q,"expected_version":1,"status":"in_progress"}`, lookup().ID)
				case boundary + 3:
					switch scenario {
					case "owned":
						return "work_item_transition", fmt.Sprintf(`{"work_item_id":%q,"expected_version":2,"status":"completed"}`, lookup().ID)
					case "external", "external-rejected":
						title := "Updated outside the tool loop"
						if _, err := application.NewWorkItemService(st).Update(ctx, application.UpdateWorkItemRequest{ID: lookup().ID, ExpectedVersion: 2, Title: &title}); err != nil {
							t.Errorf("external edit: %v", err)
						}
					case "permission":
						_, err := application.NewThreadExecutionPermissionService(st, domain.ExecutionPermissionRuntimeCapabilities{}).Change(ctx, application.ChangeThreadExecutionPermissionRequest{
							ThreadID: input.ThreadID, Mode: "auto", OperationKey: "switch-at-next-segment", RequestedBy: "test_operator", Reason: "switch while inspecting the board",
						})
						if err != nil {
							t.Errorf("permission switch: %v", err)
						}
					}
				}
				if rejected && n == boundary+3 {
					return "workspace_read", `{"version":"invalid-version","path":"rejected-only.md"}`
				}
				return "workspace_read", fmt.Sprintf(`{"version":"agent-code-tools.v1","path":"README.md","start_line":%d,"end_line":%d}`, n, n)
			})
			window := llm.DefaultContextWindow()
			window.Source, window.WindowTokens = "test_board_window", 128*1024
			if err := router.SetContextWindow(llm.ModelRef{Provider: "deepseek", Model: "model"}, window); err != nil {
				t.Fatal(err)
			}
			service := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st),
				application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithGeneratedContextCompaction(false))
			result, err := service.Execute(ctx, input)
			if err != nil || len(wire) != total+1 {
				t.Fatalf("board journey stopped after %d requests: %v", len(wire), err)
			}
			step := result.Execution.Execution.Steps[0]
			var previous deepSeekReadWireRequest
			for n := 1; n <= total+1; n++ {
				current := <-wire
				if n == boundary+1 || n == boundary+2 || scenario == "owned" && (n == 2*boundary+1 || n == 2*boundary+2) {
					if len(current.Tools) == 0 || !bytes.Equal(previous.Tools, current.Tools) || !bytes.Equal(previous.System, current.System) ||
						len(current.Messages) != len(previous.Messages)+2 || !reflect.DeepEqual(previous.Messages, current.Messages[:len(previous.Messages)]) {
						t.Fatalf("request %d rewrote a prior board or lost the prefix: messages=%d->%d tools=%d turn=%d", n, len(previous.Messages), len(current.Messages), len(current.Tools), step.Turn)
					}
				}
				if n == boundary+1 || scenario == "owned" && n == 2*boundary+1 {
					last := string(current.Messages[len(current.Messages)-1])
					want := `\"active_count\":1`
					if n == 2*boundary+1 {
						want = `\"active_count\":0`
					}
					if strings.Count(last, "work_board.v1") != 1 || !strings.Contains(last, want) ||
						n == boundary+1 && (!strings.Contains(last, "Verify examples") || !strings.Contains(last, "in_progress")) {
						t.Fatalf("request %d did not append exactly the latest board state", n)
					}
				}
				if scenario != "owned" && n == boundary+4 {
					raw, _ := json.Marshal(current.Messages)
					if rejected && (!bytes.Contains(raw, []byte("tool_feedback")) || bytes.Contains(raw, []byte("rejected-only.md"))) {
						t.Fatal("correction lost the rejection feedback or replayed an invalid call")
					}
					rebuilt := bytes.Contains(raw, []byte("supervisor_input_delivery.v1"))
					if scenario == "rejected" {
						if rebuilt || !bytes.Contains(raw, []byte("Verify examples")) {
							t.Fatal("unchanged board lost its native continuation on rejection")
						}
					} else if !rebuilt || strings.HasPrefix(scenario, "external") && !bytes.Contains(raw, []byte("Updated outside the tool loop")) {
						t.Fatal("did not restore current context immediately after an external update")
					}
				}
				if !rejected && scenario != "owned" && n == total+1 && len(current.Tools) != 0 {
					t.Fatal("expected the normal scheduling decision after invalidation")
				}
				previous = current
			}
			item := lookup()
			if scenario == "owned" && (item.Version != 3 || item.Status != domain.WorkItemCompleted || step.Turn != 3 || step.ToolCalls != total) {
				t.Fatalf("owned item status=%s version=%d turn=%d calls=%d", item.Status, item.Version, step.Turn, step.ToolCalls)
			}
			if scenario == "permission" {
				permission, err := st.GetRunExecutionPermission(ctx, run.ID)
				if err != nil || permission.Mode != domain.RunExecutionPermissionAuto {
					t.Fatalf("permission=%s err=%v", permission.Mode, err)
				}
			}
		})
	}
}

func TestSupervisorDeepSeekRepeatedPatchAcrossSegments(t *testing.T) {
	const boundary = domain.MaxSupervisorToolRounds
	st, _, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 3, MaxToolCalls: 64}, "deepseek/model", nil)
	const original = "original text\n"
	patch := fmt.Sprintf(`{"version":"agent-code-tools.v1","action":"propose_patch","path":"README.md","expected_sha256":%q,"replacements":[{"old_text":"original","new_text":"draft","expected_occurrences":1},{"old_text":"missing anchor","new_text":"unused","expected_occurrences":1}]}`, fileedit.HashText(original))
	router, wire := newDeepSeekToolRouter(t, boundary+1, 0, func(n int32) (string, string) {
		if n >= boundary {
			return "workspace_change", patch
		}
		return "workspace_read", `{"version":"agent-code-tools.v1","path":"README.md","start_line":1,"end_line":1}`
	})
	service := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st),
		application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithGeneratedContextCompaction(false))
	if _, err := service.Execute(t.Context(), input); err != nil || len(wire) != boundary+2 {
		t.Fatalf("requests=%d err=%v", len(wire), err)
	}
	for n := 1; n <= boundary+2; n++ {
		request := <-wire
		if n <= boundary {
			continue
		}
		raw, _ := json.Marshal(request.Messages)
		if bytes.Contains(raw, []byte("supervisor_input_delivery.v1")) || bytes.Count(raw, []byte("Draft matched through edit 1.")) != n-boundary ||
			bytes.Count(raw, []byte("Repeated propose_patch conflict at edit 2")) != n-boundary-1 {
			t.Fatalf("request %d should advise only after the second visible conflict", n)
		}
	}
	if raw, err := os.ReadFile(filepath.Join(root, "README.md")); err != nil || string(raw) != original {
		t.Fatalf("a failed patch changed the file: %v", err)
	}
}

func TestSupervisorDeepSeekKeepsNativePrefixAcrossToolSegments(t *testing.T) {
	t.Run("room for two segments", func(t *testing.T) { testDeepSeekSegmentWindow(t, false) })
	t.Run("falls back under pressure", func(t *testing.T) { testDeepSeekSegmentWindow(t, true) })
}

func testDeepSeekSegmentWindow(t *testing.T, pressure bool) {
	hasReceipt := func(wire deepSeekReadWireRequest) bool {
		return slices.ContainsFunc(wire.Messages, func(message json.RawMessage) bool {
			return bytes.Contains(message, []byte("supervisor_input_delivery.v1"))
		})
	}
	reads := 2*domain.MaxSupervisorToolRounds + 1
	window := llm.DefaultContextWindow()
	window.Source, window.WindowTokens = "test_segment_window", 128*1024
	if pressure {
		reads--
		window.WindowTokens = 32 * 1024
	}
	project := &projectconfig.Effective{Protocol: projectconfig.ProtocolVersion, TestCommandID: "test.go"}
	st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 4, MaxToolCalls: 2*domain.MaxSupervisorToolRounds + 4}, "deepseek/model", project)
	input.Content = "Read the example and report the result."
	if err := os.WriteFile(filepath.Join(root, "README.md"), []byte("first line\nsecond line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	router, recorded := newDeepSeekReadRouter(t, int32(reads), 0)
	if err := router.SetContextWindow(llm.ModelRef{Provider: "deepseek", Model: "model"}, window); err != nil {
		t.Fatal(err)
	}
	service := application.NewThreadTurnService(st, application.NewRunLifecycleControlService(st),
		application.NewRunExecutionHandoffService(st, router, policy.NewDefaultChecker()).WithGeneratedContextCompaction(false))
	result, err := service.Execute(t.Context(), input)
	if err != nil {
		t.Errorf("failed after %d requests: %v", len(recorded), err)
		for n := 1; len(recorded) > 0; n++ {
			wire := <-recorded
			if n >= domain.MaxSupervisorToolRounds {
				t.Logf("request %d messages=%d tools=%t receipt=%t", n, len(wire.Messages), len(wire.Tools) > 0, hasReceipt(wire))
			}
		}
		return
	}
	if len(recorded) != reads+1 {
		t.Fatalf("got %d requests, want one per real tool batch plus the final answer", len(recorded))
	}
	step := result.Execution.Execution.Steps[0]
	if pressure {
		fallbackAt := 0
		for n := 1; n <= reads+1; n++ {
			wire := <-recorded
			if fallbackAt == 0 && hasReceipt(wire) {
				fallbackAt = n
			}
			if n == reads+1 && len(wire.Tools) > 0 {
				t.Fatal("normal no-tool decision was skipped after context pressure")
			}
		}
		if fallbackAt <= domain.MaxSupervisorToolRounds+1 || fallbackAt > reads || step.Turn != 2 || step.ToolCalls != reads {
			t.Fatalf("expected a live continuation followed by a receipt, got fallback=%d turn=%d calls=%d", fallbackAt, step.Turn, step.ToolCalls)
		}
		t.Logf("restored durable receipts on request %d", fallbackAt)
		return
	}
	if step.ModelAttempts != reads+1 || step.ToolCalls != reads || step.ToolRounds != reads || step.Turn != 3 || step.ToolBoundary || step.Checkpoint.TotalTokens != int64(4*(reads+1)) {
		t.Fatalf("unexpected segment accounting: attempts=%d calls=%d rounds=%d turn=%d boundary=%t tokens=%d", step.ModelAttempts, step.ToolCalls, step.ToolRounds, step.Turn, step.ToolBoundary, step.Checkpoint.TotalTokens)
	}
	previous := <-recorded
	for n := 2; n <= reads+1; n++ {
		current := <-recorded
		if !bytes.Equal(previous.System, current.System) || !bytes.Equal(previous.Tools, current.Tools) || len(current.Tools) == 0 {
			t.Fatalf("request %d changed system or tools", n)
		}
		if len(current.Messages) != len(previous.Messages)+2 || !reflect.DeepEqual(previous.Messages, current.Messages[:len(previous.Messages)]) {
			t.Fatalf("request %d rewrote the prefix: %d then %d Messages entries", n, len(previous.Messages), len(current.Messages))
		}
		previous = current
	}
	history, err := st.ListSessionMessages(t.Context(), run.SessionID, true)
	if err != nil {
		t.Fatal(err)
	}
	users, answers, evidence := 0, 0, 0
	for _, msg := range history {
		switch msg.Provenance.SourceKind {
		case session.SourceOperatorMessage:
			users++
		case session.SourceModelResponse:
			answers++
		case session.SourceToolResult:
			evidence++
		}
	}
	if users != 1 || answers != 1 || evidence != 3 {
		t.Fatalf("durable transcript: users=%d answers=%d tool segments=%d", users, answers, evidence)
	}
	assertOneBoundaryTranscriptInput(t, st, input.ThreadID, input.Content)
	ledger, err := st.ListRunEvents(t.Context(), run.ID)
	if err != nil {
		t.Fatal(err)
	}
	rolled := 0
	for _, event := range ledger {
		if event.Type == events.AgentTurnCompletedEvent && strings.Contains(event.PayloadJSON, `"host_scheduled":true`) {
			rolled++
			if strings.Contains(event.PayloadJSON, `"assistant_message_id"`) || strings.Contains(event.PayloadJSON, `"usage"`) ||
				!strings.Contains(event.PayloadJSON, `"tool_round_boundary":true`) {
				t.Fatal("host rollover attributed a model response or lost the boundary")
			}
		}
	}
	if rolled != 2 || countEventType(ledger, events.ModelCompletedEvent) != reads+1 {
		t.Fatalf("rollovers=%d, model completions=%d", rolled, countEventType(ledger, events.ModelCompletedEvent))
	}
}
