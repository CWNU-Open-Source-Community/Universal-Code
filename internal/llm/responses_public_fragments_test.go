package llm

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

// Exercise the SSE reader as well as the task accumulator. The same output
// must have the same bytes and call identity regardless of provider pacing.
func TestResponsesFragmentedPublicItems(t *testing.T) {
	for _, fine := range []bool{false, true} {
		t.Run(fmt.Sprintf("fine-%t", fine), func(t *testing.T) {
			const bodyPart = "<p>图</p>"
			const count = 6200
			body := strings.Repeat(bodyPart, count)
			const prefix = `{"path":"demo.html","content":"`
			const suffix = `"}`
			args := prefix + body + suffix
			var sse strings.Builder
			send := func(payload string) { sse.WriteString("data: " + payload + "\n\n") }
			send(`{"type":"response.created","response":{"id":"resp_a","model":"m","object":"response","status":"in_progress"}}`)
			emit := func(kind, id, first, last string) {
				event := func(delta string) string {
					return fmt.Sprintf(`{"type":"response.%s.delta","item_id":%q,"delta":%q}`, kind, id, delta)
				}
				send(event(first))
				if fine {
					left, mid, right := event("<p>"), event("图"), event("</p>")
					for range count {
						send(left)
						send(mid)
						send(right)
					}
				} else {
					send(event(body))
				}
				send(event(last))
			}
			send(`{"type":"response.output_item.added","item":{"type":"message","id":"msg","role":"assistant","status":"in_progress"}}`)
			emit("output_text", "msg", "<body>", "</body>")
			want := "<body>" + body + "</body>"
			send(fmt.Sprintf(`{"type":"response.output_item.done","item":{"type":"message","id":"msg","role":"assistant","status":"completed","content":[{"type":"output_text","text":%q}]}}`, want))
			send(`{"type":"response.output_item.added","item":{"id":"f","type":"function_call","name":"workspace_change","call_id":"c","status":"in_progress"}}`)
			emit("function_call_arguments", "f", prefix, suffix)
			send(fmt.Sprintf(`{"type":"response.function_call_arguments.done","name":"workspace_change","item_id":"f","arguments":%q}`, args))
			send(`{"type":"response.metadata","response_id":"resp_a","metadata":{"opaque":true}}`)
			send(fmt.Sprintf(`{"type":"response.output_item.done","item":{"id":"f","type":"function_call","name":"workspace_change","call_id":"c","status":"completed","arguments":%q}}`, args))
			send(`{"type":"response.completed","response":{"id":"resp_a","model":"m","object":"response","status":"completed","usage":{"input_tokens":2,"output_tokens":37204,"total_tokens":37206}}}`)
			p := newTestResponsesProvider(t, "https://example.invalid")
			stream, err := NewItemStreamAccumulator("turn", p.Name(), "m")
			if err != nil {
				t.Fatal(err)
			}
			chunks := make(chan ChatChunk, 8)
			go p.readStream(t.Context(), io.NopCloser(strings.NewReader(sse.String())), "m", chunks)
			var text, arguments strings.Builder
			var done ChatChunk
			for c := range chunks {
				if c.Err != nil {
					t.Fatal(c.Err)
				}
				norm, events, err := stream.Consume(c)
				if err != nil {
					t.Fatal(err)
				}
				if text.Len() == 0 && norm.Text != "" && norm.Text != "<body>" {
					t.Fatal("first text update was delayed")
				}
				text.WriteString(norm.Text)
				for _, e := range events {
					if e.ArgumentDelta != "" {
						if arguments.Len() == 0 && e.ArgumentDelta != prefix {
							t.Fatal("first argument update was delayed")
						}
						arguments.WriteString(e.ArgumentDelta)
					}
				}
				if norm.Done {
					done = norm
				}
			}
			if text.String() != want || arguments.String() != args || !done.Done || len(done.ToolCalls) != 1 ||
				string(done.ToolCalls[0].Arguments) != args || done.ToolCalls[0].Name != "workspace_change" ||
				done.Usage == nil || done.Usage.TotalTokens != 37206 || done.Replay == nil || stream.Sequence() >= MaxItemStreamEvents {
				t.Fatalf("lost data text=%d args=%d calls=%d events=%d", text.Len(), arguments.Len(), len(done.ToolCalls), stream.Sequence())
			}
			t.Logf("normalized events=%d text=%d args=%d", stream.Sequence(), text.Len(), arguments.Len())
		})
	}
}

func TestResponsesWireAndPublicBudgetsAreIndependent(t *testing.T) {
	s := responsesStreamState{provider: "test", selectedModel: "model", items: map[string]*responsesStreamItem{}}
	consume := func(data string) *ChatChunk {
		chunk, _, err := s.consume([]byte(data))
		if err != nil {
			t.Fatal(err)
		}
		return chunk
	}
	consume(`{"type":"response.created","response":{"id":"r","model":"model","object":"response","status":"in_progress"}}`)
	consume(`{"type":"response.output_item.added","item":{"id":"thought","type":"reasoning","status":"in_progress"}}`)
	for range MaxItemStreamEvents + 2 {
		if c := consume(`{"type":"response.reasoning_summary_text.delta","item_id":"thought","delta":"x"}`); c != nil {
			t.Fatal("private data escaped")
		}
	}
	if s.events.sequence != 1 {
		t.Fatal("private deltas consumed public sequences")
	}
	// Interleaved message boundaries may change the current item before flush.
	var text strings.Builder
	for _, id := range []string{"a", "b"} {
		consume(fmt.Sprintf(`{"type":"response.output_item.added","item":{"id":%q,"type":"message","status":"in_progress","role":"assistant"}}`, id))
		for _, v := range []string{id, "1", "2"} {
			if c := consume(fmt.Sprintf(`{"type":"response.output_text.delta","item_id":%q,"delta":%q}`, id, v)); c != nil {
				text.WriteString(c.Text)
			}
		}
	}
	for _, id := range []string{"b", "a"} {
		c := consume(fmt.Sprintf(`{"type":"response.output_item.done","item":{"id":%q,"type":"message","status":"completed","role":"assistant","content":[{"type":"output_text","text":%q}]}}`, id, id+"12"))
		text.WriteString(c.Text)
	}
	if text.String() != "a12b12" {
		t.Fatal("interleaved message changed text order")
	}
	meta := []byte(`{"type":"response.metadata","response_id":"r","metadata":{}}`)
	s.wireBytes = maxResponsesStreamBytes - len(meta)
	consume(string(meta))
	if _, _, err := s.consume(meta); err == nil {
		t.Fatal("wire byte budget not enforced")
	}
}

func TestResponsesIncompleteFunctionNeverExecutes(t *testing.T) {
	s := responsesStreamState{provider: "test", selectedModel: "model", items: map[string]*responsesStreamItem{}}
	for _, data := range []string{
		`{"type":"response.created","response":{"id":"r","model":"model","object":"response","status":"in_progress"}}`,
		`{"type":"response.output_item.added","item":{"id":"f","type":"function_call","name":"workspace_change","call_id":"c","status":"in_progress"}}`,
		`{"type":"response.function_call_arguments.delta","item_id":"f","delta":"{"}`,
		`{"type":"response.function_call_arguments.delta","item_id":"f","delta":" "}`,
		`{"type":"response.function_call_arguments.delta","item_id":"f","delta":" "}`,
	} {
		if _, _, err := s.consume([]byte(data)); err != nil {
			t.Fatal(err)
		}
	}
	out := []byte(`{"type":"response.incomplete","response":{"id":"r","model":"model","object":"response","status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5}}}`)
	c, done, err := s.consume(out)
	if err != nil || !done || c == nil || c.Done || ProviderErrorReason(c.Err) != ProviderFailureOutputLimit || len(c.ToolCalls) > 0 || c.Replay != nil || c.Usage == nil || c.Usage.TotalTokens != 5 {
		t.Fatalf("invalid incomplete terminal: %v", err)
	}
}
