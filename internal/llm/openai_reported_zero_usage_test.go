package llm

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Use the provider entry points and the same pricing predicate consumed by
// the run ledger. Unknown legacy usage must not turn into an observed zero.
func TestOpenAIExplicitZeroUsageCanSettleAcrossWireForms(t *testing.T) {
	for _, responses := range []bool{false, true} {
		t.Run(fmt.Sprintf("responses_%t", responses), func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req struct{ Stream bool }
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				if responses {
					const result = `{"id":"r","object":"response","status":"completed","model":"model-local","output":[{"id":"message","type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":"ok"}]}],"usage":{"input_tokens":0,"output_tokens":0,"total_tokens":0,"input_tokens_details":{"cached_tokens":0}}}`
					if !req.Stream {
						fmt.Fprint(w, result)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					for _, event := range []string{`{"type":"response.created","response":{"id":"r","object":"response","model":"model-local","status":"in_progress"}}`, `{"type":"response.output_item.added","item":{"id":"message","type":"message","role":"assistant","status":"in_progress"}}`, `{"type":"response.output_item.done","item":{"id":"message","type":"message","role":"assistant","status":"completed","content":[{"type":"output_text","text":"ok"}]}}`, `{"type":"response.completed","response":` + result + `}`} {
						fmt.Fprintf(w, "data: %s\n\n", event)
					}
				} else {
					const usage = `{"prompt_tokens":0,"completion_tokens":0,"total_tokens":0,"prompt_cache_hit_tokens":0,"prompt_cache_miss_tokens":0}`
					if !req.Stream {
						fmt.Fprint(w, `{"id":"r","model":"model-local","choices":[{"index":0,"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}],"usage":`+usage+`}`)
						return
					}
					w.Header().Set("Content-Type", "text/event-stream")
					for _, event := range []string{`{"id":"r","model":"model-local","choices":[{"index":0,"delta":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`, `{"id":"r","model":"model-local","choices":[],"usage":` + usage + `}`, `[DONE]`} {
						fmt.Fprintf(w, "data: %s\n\n", event)
					}
				}
			}))
			defer srv.Close()
			var p Provider
			if responses {
				p = newTestResponsesProvider(t, srv.URL)
			} else {
				var err error
				p, err = NewOpenAICompatibleProvider(OpenAICompatibleConfig{Name: "fixture", BaseURL: srv.URL, APIKey: "fixture", DefaultModel: "model-local"})
				if err != nil {
					t.Fatal(err)
				}
			}
			req := ChatRequest{Messages: []Message{{Role: "user", Content: "hello"}}}
			res, err := p.Chat(t.Context(), req)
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
				if ch.Done {
					terminal = ch.Usage
				}
			}
			if terminal == nil || *terminal != res.Usage {
				t.Fatalf("stream and buffered receipt differ: stream=%+v buffered=%+v", terminal, res.Usage)
			}
			var stored Usage
			data, err := json.Marshal(res.Usage)
			if err != nil || json.Unmarshal(data, &stored) != nil {
				t.Fatal("could not round-trip receipt")
			}
			if !stored.ZeroTokensReported || !stored.TokensKnownForPricing() || !stored.CacheUsageReported {
				t.Fatalf("explicit usage cannot settle after persistence: %s", data)
			}
		})
	}
}

func TestOpenAIUsageNeedsEveryCounterBeforeRecordingZero(t *testing.T) {
	for _, responses := range []bool{false, true} {
		input, output := "prompt_tokens", "completion_tokens"
		if responses {
			input, output = "input_tokens", "output_tokens"
		}
		for _, tc := range []struct {
			name             string
			fields           map[string]any
			valid, knownZero bool
		}{
			{"empty", map[string]any{}, false, false}, {"missing_output", map[string]any{input: 0, "total_tokens": 0}, false, false}, {"missing_total", map[string]any{input: 0, output: 0}, false, false},
			{"null_input", map[string]any{input: nil, output: 0, "total_tokens": 0}, false, false}, {"inconsistent_total", map[string]any{input: 0, output: 0, "total_tokens": 1}, false, false},
			{"cache_exceeds_zero", map[string]any{input: 0, output: 0, "total_tokens": 0, input + "_details": map[string]int{"cached_tokens": 1}}, false, false},
			{"reported_zero", map[string]any{input: 0, output: 0, "total_tokens": 0}, true, true}, {"zero_output_only", map[string]any{input: 1, output: 0, "total_tokens": 1}, true, false},
		} {
			t.Run(fmt.Sprintf("%t/%s", responses, tc.name), func(t *testing.T) {
				data, err := json.Marshal(tc.fields)
				if err != nil {
					t.Fatal(err)
				}
				var usage Usage
				if responses {
					var wire openAIResponsesUsage
					if err = json.Unmarshal(data, &wire); err == nil {
						usage, err = normalizeResponsesUsage(&wire)
					}
				} else {
					var wire openAIUsage
					if err = json.Unmarshal(data, &wire); err == nil {
						usage, err = normalizeOpenAIUsage(wire)
					}
				}
				if (err == nil) != tc.valid || (err == nil && (usage.ZeroTokensReported != tc.knownZero || !usage.TokensKnownForPricing())) {
					t.Fatalf("counts=%s usage=%+v error=%v", data, usage, err)
				}
			})
		}
	}
}
