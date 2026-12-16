package llm

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

// A model can stream each tag and character separately. The complete file is
// within both byte limits, regardless of how the transport divides it.
func TestAnthropicFragmentedPublicOutput(t *testing.T) {
	const lines = 6200
	const start = "<!doctype html><body>"
	const end = "</body>"
	body := strings.Repeat("<p>图</p>", lines)
	for _, tc := range []struct {
		name, block, delta, prefix, suffix, stop string
	}{
		{"tool", `{"type":"tool_use","id":"write","name":"workspace_change","input":{}}`,
			`{"type":"input_json_delta","partial_json":%q}`,
			`{"version":"agent-code-tools.v1","action":"create","path":"demo.html","expected_sha256":"missing","content":"` + start, end + `"}`, "tool_use"},
		{"text", `{"type":"text","text":""}`, `{"type":"text_delta","text":%q}`, start, end, "end_turn"},
	} {
		for _, fine := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fine-%t", tc.name, fine), func(t *testing.T) {
				want := tc.prefix + body + tc.suffix
				var sse strings.Builder
				send := func(event string) {
					sse.WriteString("data: " + event + "\n\n")
				}
				send(`{"type":"message_start","message":{"id":"msg_public","model":"model","usage":{"input_tokens":7}}}`)
				send(`{"type":"content_block_start","index":0,"content_block":` + tc.block + `}`)
				delta := func(part string) string {
					return `{"type":"content_block_delta","index":0,"delta":` + fmt.Sprintf(tc.delta, part) + `}`
				}
				send(delta(tc.prefix))
				if fine {
					open, value, closeTag := delta("<p>"), delta("图"), delta("</p>")
					for range lines {
						send(open)
						send(value)
						send(closeTag)
					}
				} else {
					send(delta(body))
				}
				send(delta(tc.suffix))
				send(`{"type":"content_block_stop","index":0}`)
				send(`{"type":"message_delta","delta":{"stop_reason":"` + tc.stop + `"},"usage":{"output_tokens":18000}}`)
				send(`{"type":"message_stop"}`)

				provider := &AnthropicCompatibleProvider{name: "fixture", baseURL: "https://example.invalid"}
				stream, err := NewItemStreamAccumulator("local", provider.name, "model")
				if err != nil {
					t.Fatal(err)
				}
				chunks := make(chan ChatChunk, 8)
				go provider.readStream(t.Context(), io.NopCloser(strings.NewReader(sse.String())), "model", chunks)
				var text, arguments strings.Builder
				var final ChatChunk
				var firstUpdate int
				var sawProgress bool
				for chunk := range chunks {
					if chunk.Err != nil {
						t.Fatal(chunk.Err)
					}
					normalized, events, err := stream.Consume(chunk)
					if err != nil {
						t.Fatalf("%d-byte output rejected at event %d: %v", len(want), stream.Sequence()+1, err)
					}
					text.WriteString(normalized.Text)
					for _, event := range events {
						arguments.WriteString(event.ArgumentDelta)
					}
					n := text.Len() + arguments.Len()
					if firstUpdate == 0 {
						firstUpdate = n
					}
					if n > len(tc.prefix) && n < len(want) {
						sawProgress = true
					}
					if normalized.Done {
						final = normalized
					}
				}
				items := stream.Items()
				t.Logf("%d bytes delivered in %d item events", len(want), stream.Sequence())
				if firstUpdate != len(tc.prefix) || !sawProgress || final.Usage == nil || final.Usage.TotalTokens != 18007 || stream.Sequence() > MaxItemStreamEvents ||
					len(items) != 1 || items[0].Status != StreamItemCompleted {
					t.Fatal("missing progress, terminal, usage or completed item")
				}
				if tc.name == "tool" {
					if text.Len() != 0 || arguments.String() != want || items[0].ArgumentBytes != len(want) ||
						len(final.ToolCalls) != 1 || string(final.ToolCalls[0].Arguments) != want {
						t.Fatal("tool arguments were lost, duplicated, altered or exposed as text")
					}
				} else if text.String() != want || arguments.Len() != 0 || len(final.ToolCalls) != 0 {
					t.Fatal("public text changed or became a call")
				}
			})
		}
	}
}

func TestAnthropicFragmentedToolInputRemainsStrict(t *testing.T) {
	for _, tc := range []struct {
		stop, tail string
		reason     ProviderFailureReason
	}{
		{"tool_use", `,"path":"b"}`, ProviderFailureProtocolIncompatible},
		{"max_tokens", `,"content":"partial`, ProviderFailureOutputLimit},
	} {
		t.Run(tc.stop, func(t *testing.T) {
			var sse strings.Builder
			send := func(payload string) {
				sse.WriteString("data: " + payload + "\n\n")
			}
			send(`{"type":"message_start","message":{"model":"model","usage":{"input_tokens":5}}}`)
			send(`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"write","name":"workspace_change","input":{}}}`)
			for _, part := range []string{`{`, `"path"`, `:`, `"a"`, tc.tail} {
				send(fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":%q}}`, part))
			}
			send(`{"type":"content_block_stop","index":0}`)
			send(`{"type":"message_delta","delta":{"stop_reason":"` + tc.stop + `"},"usage":{"output_tokens":4}}`)
			send(`{"type":"message_stop"}`)
			provider := &AnthropicCompatibleProvider{name: "fixture", baseURL: "https://example.invalid"}
			stream, err := NewItemStreamAccumulator("local", provider.name, "model")
			if err != nil {
				t.Fatal(err)
			}
			chunks := make(chan ChatChunk, 8)
			go provider.readStream(t.Context(), io.NopCloser(strings.NewReader(sse.String())), "model", chunks)
			var final ChatChunk
			for chunk := range chunks {
				normalized, events, err := stream.Consume(chunk)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range events {
					if event.CompletedCall != nil || event.Type == StreamToolCallCompleted {
						t.Fatal("invalid fragmented arguments produced a completed tool call")
					}
				}
				final = normalized
			}
			if final.Done || len(final.ToolCalls) != 0 || ProviderErrorReason(final.Err) != tc.reason {
				t.Fatal("invalid fragmented arguments were accepted or misclassified")
			}
			if final.Usage == nil || final.Usage.TotalTokens != 9 {
				t.Fatal("rejected tool call lost its usage receipt")
			}
		})
	}
}
