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
	"sync/atomic"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
)

// A real Messages stream and a real workspace, with only the remote HTTP
// endpoint replaced. Malformed proposals never enter the tool history.
func TestFileInputRecoveryInspectsBeforeTryingAnotherEdit(t *testing.T) {
	for _, scenario := range []string{"continue", "last_tool", "mixed", "unavailable", "payment"} {
		t.Run(scenario, func(t *testing.T) {
			ctx := t.Context()
			budget := domain.Budget{MaxTurns: 10, MaxToolCalls: 10}
			patchStep := int32(5)
			if scenario == "last_tool" {
				// With one tool left a read would displace the actual edit.
				budget.MaxToolCalls, patchStep = 2, 4
			} else if scenario == "mixed" {
				patchStep = 4
			}
			st, run, root, input := toolBoundaryFixtureForRoute(t, budget, "deepseek/deepseek-flash", nil)
			input.Content = "Write a status file with a draft, then update it."
			target := filepath.Join(root, "status.txt")
			var requests atomic.Int32
			fake := kimiSupervisorTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				var req struct {
					Tools    []struct{ Name string }
					Messages []json.RawMessage
				}
				if err := json.Unmarshal(raw, &req); err != nil {
					return nil, err
				}
				n := requests.Add(1)
				if n > patchStep+1 {
					return nil, fmt.Errorf("unexpected request %d", n)
				}
				onlyRead := len(req.Tools) == 1 && req.Tools[0].Name == "workspace_read"
				wantRead := n == 4 && patchStep == 5
				if onlyRead != wantRead || bytes.Contains(raw, []byte("never-replay-this")) {
					t.Errorf("step %d: wrong tool availability or rejected data replayed", n)
				}
				// An accepted read retains the earlier instruction in its prefix.
				// It must never be repeated as guidance for the following edit.
				hint := []byte("For this request only, inspect")
				if len(req.Messages) == 0 || bytes.Contains(req.Messages[len(req.Messages)-1], hint) != wantRead || bytes.Count(raw, hint) > 1 {
					t.Errorf("step %d: unexpected recovery guidance", n)
				}
				if n == patchStep {
					hasEdit := false
					for _, tool := range req.Tools {
						hasEdit = hasEdit || tool.Name == "workspace_change"
					}
					if !hasEdit || (patchStep == 5 && !bytes.Contains(raw, []byte(fileedit.HashText("draft")))) {
						t.Error("missing current hash or edit capability")
					}
				}
				if n >= 2 && n <= patchStep {
					body, err := os.ReadFile(target)
					if err != nil || string(body) != "draft" {
						t.Errorf("step %d: changed the draft before a valid edit", n)
					}
				}
				w := httptest.NewRecorder()
				if n == 3 && scenario == "payment" {
					w.WriteHeader(http.StatusPaymentRequired)
					return w.Result(), nil
				}
				w.Header().Set("Content-Type", "text/event-stream")
				event := func(m map[string]any) { boundaryAnthropicEvent(w, m) }
				event(map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg-%d", n), "model": "deepseek-flash", "usage": map[string]any{"input_tokens": 330, "output_tokens": 0}}})
				reason := "tool_use"
				index := 0
				if n == patchStep+1 {
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
					event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": rootActionResponse(domain.RootActionFinish, "Updated status.txt.", "", "")}})
					reason = "end_turn"
				} else {
					name := "workspace_change"
					args := `{"path":"never-replay-this",`
					switch {
					case scenario == "mixed" && (n == 2 || n == 3):
						// A valid edit followed by a malformed read is not a bad
						// file proposal. The whole batch must still be rejected.
						valid := fmt.Sprintf(`{"version":"agent-code-tools.v1","action":"propose_patch","path":"status.txt","expected_sha256":%q,"replacements":[{"old_text":"draft","new_text":"unexpected","expected_occurrences":1}]}`, fileedit.HashText("draft"))
						event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "name": "workspace_change", "id": fmt.Sprintf("valid-%d", n), "input": map[string]any{}}})
						event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": valid}})
						event(map[string]any{"type": "content_block_stop", "index": 0})
						index, name = 1, "workspace_read"
					case n == 1:
						args = `{"version":"agent-code-tools.v1","action":"create","path":"status.txt","expected_sha256":"missing","content":"draft"}`
					case wantRead:
						name = "workspace_read"
						if scenario != "unavailable" {
							args = `{"version":"agent-code-tools.v1","path":"status.txt","start_line":1,"end_line":1}`
						}
					case n == patchStep:
						args = fmt.Sprintf(`{"version":"agent-code-tools.v1","action":"propose_patch","path":"status.txt","expected_sha256":%q,"replacements":[{"old_text":"draft","new_text":"ready","expected_occurrences":1}]}`, fileedit.HashText("draft"))
					}
					event(map[string]any{"type": "content_block_start", "index": index, "content_block": map[string]any{"type": "tool_use", "name": name, "id": fmt.Sprintf("step-%d", n), "input": map[string]any{}}})
					event(map[string]any{"type": "content_block_delta", "index": index, "delta": map[string]any{"type": "input_json_delta", "partial_json": args}})
				}
				event(map[string]any{"type": "content_block_stop", "index": index})
				event(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": reason}, "usage": map[string]any{"output_tokens": 70}})
				event(map[string]any{"type": "message_stop"})
				return w.Result(), nil
			})
			_, executeErr := flashStreamThreadWithHandoff(t, st, st, run, fake, true).Execute(ctx, input)
			thread, err := st.GetThread(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, thread.LastRunID, 0, 24)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := os.ReadFile(target)
			if err != nil {
				t.Fatal(err)
			}
			if scenario == "continue" || scenario == "last_tool" || scenario == "mixed" {
				if executeErr != nil || requests.Load() != patchStep+1 || string(actual) != "ready" || len(rounds) != int(patchStep)-2 ||
					(scenario == "continue" && (len(rounds[1].Calls) != 1 || rounds[1].Calls[0].ToolName != "workspace_read")) {
					t.Fatalf("recovery requests=%d rounds=%d file=%q error=%v", requests.Load(), len(rounds), actual, executeErr)
				}
			} else {
				expected := int32(4)
				if scenario == "payment" {
					expected = 3
				}
				if executeErr == nil || requests.Load() != expected || len(rounds) != 1 || string(actual) != "draft" {
					t.Fatalf("unexpected retry or write: requests=%d rounds=%d error=%v", requests.Load(), len(rounds), executeErr)
				}
			}
		})
	}
}
