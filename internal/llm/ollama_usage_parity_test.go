package llm

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOllamaUsageParityAcrossStreamingModes(t *testing.T) {
	for _, fixture := range []struct {
		name                  string
		input, output         *int
		wantInput, wantOutput int
	}{
		{"omitted", nil, nil, 0, 200},
		{"reported_input_only", new(73), nil, 73, 200},
		{"reported_output_only", nil, new(91), 0, 91},
		{"reported_zero_input", new(0), new(91), 0, 91},
		{"both_reported", new(73), new(91), 73, 91},
	} {
		t.Run(fixture.name, func(t *testing.T) {
			text := strings.Repeat("word", 200)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Stream bool }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				frame := map[string]any{"model": "model", "message": map[string]any{"role": "assistant", "content": text}, "done": true, "done_reason": "stop"}
				if fixture.input != nil {
					frame["prompt_eval_count"] = *fixture.input
				}
				if fixture.output != nil {
					frame["eval_count"] = *fixture.output
				}
				enc := json.NewEncoder(w)
				if req.Stream {
					w.Header().Set("Content-Type", "application/x-ndjson")
					for _, part := range []string{text[:720], text[720:]} {
						if err := enc.Encode(map[string]any{"model": "model", "message": map[string]any{"role": "assistant", "content": part}}); err != nil {
							t.Error(err)
							return
						}
					}
					delete(frame, "message")
				} else {
					w.Header().Set("Content-Type", "application/json")
				}
				if err := enc.Encode(frame); err != nil {
					t.Error(err)
				}
			}))
			defer srv.Close()
			p := newTestOllamaProvider(t, srv)
			req := ChatRequest{Model: "model", MaxTokens: 256, Messages: []Message{{Role: "user", Content: "say hi"}}}
			normal, err := p.Chat(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			stream, err := p.StreamChat(t.Context(), req)
			if err != nil {
				t.Fatal(err)
			}
			var terminal *Usage
			for ch := range stream {
				if ch.Err != nil {
					t.Fatal(ch.Err)
				}
				if ch.Done && ch.Usage != nil {
					terminal = ch.Usage
				}
			}
			if terminal == nil || *terminal != normal.Usage {
				t.Fatalf("same response, different usage: chat=%+v, stream=%+v", normal.Usage, terminal)
			}
			if normal.Usage.OutputTokens != fixture.wantOutput || (fixture.input != nil && normal.Usage.InputTokens != fixture.wantInput) || (fixture.input == nil && normal.Usage.InputTokens <= 0) {
				t.Fatalf("wrong independent usage: %+v", normal.Usage)
			}
		})
	}
}

func TestOllamaRejectsInvalidReportedUsage(t *testing.T) {
	for _, input := range []int{-1, int(^uint(0) >> 1)} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_ = json.NewEncoder(w).Encode(map[string]any{"model": "model", "message": map[string]any{"role": "assistant", "content": "ok"}, "done": true, "prompt_eval_count": input, "eval_count": 1})
		}))
		provider := newTestOllamaProvider(t, server)
		req := ChatRequest{Model: "model", MaxTokens: 16, Messages: []Message{{Role: "user", Content: "hi"}}}
		if _, err := provider.Chat(t.Context(), req); err == nil {
			t.Fatalf("Chat accepted invalid token counts: (%d,1)", input)
		}
		chunks, err := provider.StreamChat(t.Context(), req)
		if err != nil {
			server.Close()
			t.Fatal(err)
		}
		failed := false
		for ch := range chunks {
			if ch.Done || ch.Usage != nil {
				t.Fatalf("invalid count escaped on stream: %+v", ch)
			}
			if ch.Err != nil {
				failed = true
			}
		}
		server.Close()
		if !failed {
			t.Fatalf("StreamChat accepted invalid token counts: (%d,1)", input)
		}
	}
}
