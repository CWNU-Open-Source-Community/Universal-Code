package application_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

type invalidInputAccountingFault struct {
	*store.SQLiteStore
	failed bool
}

func (s *invalidInputAccountingFault) RecordSupervisorModelFailedWithUsage(ctx context.Context, cp domain.SupervisorCheckpoint, attempt llm.ModelAttempt, usage llm.Usage, tools int) (domain.SupervisorCheckpoint, error) {
	if attempt.TransportNumber() == 2 {
		s.failed = true
		return domain.SupervisorCheckpoint{}, errors.New("second request accounting failed")
	}
	return s.SQLiteStore.RecordSupervisorModelFailedWithUsage(ctx, cp, attempt, usage, tools)
}

func TestAgentLoopCorrectsInvalidNativeInput(t *testing.T) {
	for _, scenario := range []struct {
		name                    string
		repeat, accountingFault bool
	}{
		{name: "correct_once"},
		{name: "bounded_corrections", repeat: true},
		{name: "unsettled_retry", accountingFault: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			repeat := scenario.repeat
			ctx := t.Context()
			st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 10, MaxToolCalls: 10}, "deepseek/deepseek-flash", nil)
			input.Content = "Create test.html with the title OK."
			target := filepath.Join(root, "test.html")
			var requests atomic.Int32
			fake := kimiSupervisorTransport(func(r *http.Request) (*http.Response, error) {
				defer r.Body.Close()
				raw, err := io.ReadAll(r.Body)
				if err != nil {
					return nil, err
				}
				n := requests.Add(1)
				if n > 3 {
					return nil, fmt.Errorf("extra model attempt %d", n)
				}
				if scenario.accountingFault && n == 1 {
					w := httptest.NewRecorder()
					w.WriteHeader(http.StatusServiceUnavailable)
					return w.Result(), nil
				}
				if bytes.Contains(raw, []byte("discard-this-payload")) ||
					bytes.Contains(raw, []byte("Your last tool batch was rejected before dispatch")) != (!scenario.accountingFault && (n == 2 || (repeat && n == 3))) ||
					bytes.Contains(raw, []byte("This has failed twice.")) != (repeat && n == 3) {
					t.Error("invalid payload was replayed or correction appeared in the wrong round")
				}
				if n == 2 {
					if _, err := os.Stat(target); !os.IsNotExist(err) {
						t.Errorf("bad batch had effects: %v", err)
					}
				}
				w := httptest.NewRecorder()
				w.Header().Set("Content-Type", "text/event-stream")
				event := func(m map[string]any) { boundaryAnthropicEvent(w, m) }
				event(map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg-%d", n), "model": "deepseek-flash", "usage": map[string]any{"input_tokens": 330, "output_tokens": 0}}})
				stop := "tool_use"
				if n == 3 && !repeat {
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "text", "text": ""}})
					event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "text_delta", "text": rootActionResponse(domain.RootActionFinish, "Created test.html.", "", "")}})
					stop = "end_turn"
				} else {
					args := `{"version":"agent-code-tools.v1","action":"create","path":"test.html","expected_sha256":"missing","content":"<title>OK</title>"}`
					if n == 1 || repeat || scenario.accountingFault {
						args = `{"path":"discard-this-payload",`
					}
					event(map[string]any{"type": "content_block_start", "index": 0, "content_block": map[string]any{"type": "tool_use", "name": "workspace_change", "id": fmt.Sprintf("edit-%d", n), "input": map[string]any{}}})
					event(map[string]any{"type": "content_block_delta", "index": 0, "delta": map[string]any{"type": "input_json_delta", "partial_json": args}})
				}
				event(map[string]any{"type": "content_block_stop", "index": 0})
				event(map[string]any{"type": "message_delta", "delta": map[string]any{"stop_reason": stop}, "usage": map[string]any{"output_tokens": 70}})
				event(map[string]any{"type": "message_stop"})
				return w.Result(), nil
			})
			fault := &invalidInputAccountingFault{SQLiteStore: st}
			var handoff application.RunExecutionHandoffStore = st
			if scenario.accountingFault {
				handoff = fault
			}
			service := flashStreamThreadWithHandoff(t, st, handoff, run, fake, true)
			_, turnErr := service.Execute(ctx, input)
			thread, err := st.GetThread(ctx, input.ThreadID)
			if err != nil {
				t.Fatal(err)
			}
			rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, thread.LastRunID, 0, 24)
			if err != nil {
				t.Fatal(err)
			}
			body, fileErr := os.ReadFile(target)
			if scenario.accountingFault {
				if !fault.failed || turnErr == nil || requests.Load() != 2 || len(rounds) != 0 || !os.IsNotExist(fileErr) {
					t.Fatalf("replanned despite unsettled second request: fault=%t requests=%d rounds=%d err=%v", fault.failed, requests.Load(), len(rounds), turnErr)
				}
			} else if repeat {
				if turnErr == nil || requests.Load() != 3 || len(rounds) != 0 || !os.IsNotExist(fileErr) {
					t.Fatalf("unbounded replan or invalid effects: requests=%d rounds=%d err=%v", requests.Load(), len(rounds), turnErr)
				}
			} else if turnErr != nil || requests.Load() != 3 || len(rounds) != 1 || len(rounds[0].Calls) != 1 || string(body) != "<title>OK</title>" {
				t.Fatalf("correction did not commit exactly once: requests=%d rounds=%d file=%v err=%v", requests.Load(), len(rounds), fileErr, turnErr)
			}
		})
	}
}
