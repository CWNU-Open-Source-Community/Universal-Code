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

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// Check the body after the actual Messages adapter has serialized the next
// request. A successful tool turn must retain its signed replay. An invalid
// proposal must contribute neither a tool pair nor an old thinking block.
func TestFlashStreamToolFeedbackPreservesOnlyAcceptedPairs(t *testing.T) {
	ctx := t.Context()
	st, run, root, input := toolBoundaryFixtureForRoute(t, domain.Budget{MaxTurns: 10, MaxToolCalls: 10}, "deepseek/deepseek-flash", nil)
	input.Content = "Read README.md, then create demo.html."
	target := filepath.Join(root, "demo.html")
	html := "<!doctype html><title>Flight</title><svg>" + strings.Repeat("<path d='M0 0L1 1'/>", 1200) + "</svg>"
	var requests atomic.Int32
	fake := kimiSupervisorTransport(func(r *http.Request) (*http.Response, error) {
		defer r.Body.Close()
		raw, err := io.ReadAll(r.Body)
		if err != nil {
			return nil, err
		}
		n := int(requests.Add(1))
		if n > 5 {
			return nil, fmt.Errorf("unexpected model request %d", n)
		}
		var req struct {
			Stream bool
			Model  string
		}
		if err := json.Unmarshal(raw, &req); err != nil {
			return nil, err
		}
		if !req.Stream || req.Model != "deepseek-flash" {
			t.Errorf("request %d: unexpected model or stream flag", n)
		}
		for _, rejected := range []string{"private-code-marker", "wire-2", "wire-3", "signed-2", "signed-3", "thought-2", "thought-3"} {
			if bytes.Contains(raw, []byte(rejected)) {
				t.Errorf("request %d replayed a rejected block", n)
			}
		}
		if n > 1 && (bytes.Count(raw, []byte("signed-1")) != 1 || bytes.Count(raw, []byte("wire-1")) != 2) {
			t.Errorf("request %d lost or repeated the original signed pair", n)
		}
		if n == 3 || n == 4 {
			if bytes.Count(raw, []byte("tool_feedback")) != 1 || !bytes.Contains(raw, []byte("not_executed")) ||
				!bytes.Contains(raw, []byte("16384")) || !bytes.Contains(raw, []byte("workspace_change")) {
				t.Errorf("request %d lacks actionable preflight feedback", n)
			}
		} else if bytes.Contains(raw, []byte("tool_feedback")) {
			t.Errorf("stale feedback at request %d", n)
		}
		if n == 5 && (bytes.Count(raw, []byte("wire-4")) != 2 || bytes.Count(raw, []byte("signed-4")) != 1) {
			t.Error("missing or duplicate file result")
		}
		if n < 5 {
			if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Errorf("unexpected early write before request %d", n)
			}
		}

		w := httptest.NewRecorder()
		w.Header().Set("Content-Type", "text/event-stream")
		send := func(m map[string]any) { boundaryAnthropicEvent(w, m) }
		block := func(typ string, index int, key string, value any) {
			send(map[string]any{"type": typ, "index": index, key: value})
		}
		start := func(index int, data map[string]any) { block("content_block_start", index, "content_block", data) }
		delta := func(index int, data map[string]any) { block("content_block_delta", index, "delta", data) }
		stop := func(index int) { send(map[string]any{"type": "content_block_stop", "index": index}) }
		send(map[string]any{"type": "message_start", "message": map[string]any{"id": fmt.Sprintf("msg-%d", n), "model": req.Model, "usage": map[string]int{"input_tokens": 100, "output_tokens": 0}}})
		start(0, map[string]any{"type": "thinking", "thinking": ""})
		delta(0, map[string]any{"type": "thinking_delta", "thinking": fmt.Sprintf("thought-%d", n)})
		delta(0, map[string]any{"type": "signature_delta", "signature": fmt.Sprintf("signed-%d", n)})
		stop(0)
		reason := "tool_use"
		if n == 5 {
			reason = "end_turn"
			start(1, map[string]any{"type": "text", "text": ""})
			delta(1, map[string]any{"type": "text_delta", "text": rootActionResponse(domain.RootActionFinish, "Created demo.html.", "Verified creation.", "")})
		} else {
			name, args := "run_code", `{"code":"return 'private-code-marker-`+strings.Repeat("长", 6200)+`';"}`
			switch n {
			case 1:
				name, args = "workspace_read", e2eReadPayload("README.md", 1, 1)
			case 4:
				name, args = "workspace_change", e2eChangeCreatePayload("demo.html", html)
			}
			start(1, map[string]any{"type": "tool_use", "id": fmt.Sprintf("wire-%d", n), "name": name, "input": map[string]any{}})
			fragments := []rune(args)
			for pos := 0; pos < len(fragments); pos += 127 {
				delta(1, map[string]any{"type": "input_json_delta", "partial_json": string(fragments[pos:min(pos+127, len(fragments))])})
			}
		}
		stop(1)
		send(map[string]any{"type": "message_delta", "delta": map[string]string{"stop_reason": reason}, "usage": map[string]int{"output_tokens": 240}})
		send(map[string]any{"type": "message_stop"})
		return w.Result(), nil
	})
	service := flashStreamThreadService(t, st, run, fake, false)
	turn, err := service.Execute(ctx, input)
	if err != nil {
		t.Fatalf("streaming turn after %d requests: %v", requests.Load(), err)
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != html || requests.Load() != 5 {
		t.Fatalf("requests=%d file size=%d error=%v", requests.Load(), len(got), err)
	}
	// The interactive thread may create a successor when it accepts
	// this message. Read receipts from the run that owns the handoff.
	thread, err := st.GetThread(ctx, input.ThreadID)
	actual := turn.Submission.Run
	if err != nil || actual.ID == "" || thread.LastRunID != actual.ID || turn.Execution == nil || turn.Execution.Execution.RunID != actual.ID {
		t.Fatalf("thread, message and execution disagree about the run: %v", err)
	}
	if actual.ID != run.ID {
		t.Log("the thread ran on a successor")
	}
	rounds, err := st.ListRunSupervisorToolRoundsPage(ctx, actual.ID, 0, 10)
	if err != nil || len(rounds) != 2 {
		t.Fatalf("executed rounds=%d error=%v", len(rounds), err)
	}
	for _, round := range rounds {
		if !round.Complete() || len(round.Calls) != 1 || round.Calls[0].Status != domain.SupervisorToolCompleted ||
			(round.Calls[0].ToolName != "workspace_read" && round.Calls[0].ToolName != "workspace_change") {
			t.Fatal("unexpected receipt in the tool ledger")
		}
	}
	assertNoRejectedToolInput(t, st, actual, nil, "private-code-marker", "signed-2", "signed-3", "thought-2", "thought-3", "wire-2", "wire-3")
}
