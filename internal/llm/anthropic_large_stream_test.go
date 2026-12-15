package llm

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestAnthropicFragmentedThinkingBeforeTool(t *testing.T) {
	// Repeating the wire field names can cost over 1 MiB even though the
	// complete thinking block is only 75,000 bytes. Both encodings must
	// deliver the same signed replay, tool call and final usage.
	const model = "deepseek-flash"
	const count = 25000
	thinking := strings.Repeat("推", count)
	for _, fragments := range []int{1, count} {
		t.Run(fmt.Sprintf("fragments-%d", fragments), func(t *testing.T) {
			var sse strings.Builder
			send := func(payload string) {
				sse.WriteString("data: " + payload + "\n\n")
			}
			send(`{"type":"message_start","message":{"id":"msg_fixture","model":"deepseek-flash","usage":{"input_tokens":12,"output_tokens":0}}}`)
			send(`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`)
			delta := fmt.Sprintf(`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":%q}}`, thinking[:len(thinking)/fragments])
			for range fragments {
				send(delta)
			}
			send(`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"private-signature"}}`)
			send(`{"type":"content_block_stop","index":0}`)
			send(`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call_fixture","name":"echo","input":{}}}`)
			send(`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"ok\":true}"}}`)
			send(`{"type":"content_block_stop","index":1}`)
			send(`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":25020}}`)
			send(`{"type":"message_stop"}`)

			provider := &AnthropicCompatibleProvider{name: "deepseek", baseURL: "https://api.deepseek.com/anthropic"}
			stream, err := NewItemStreamAccumulator("local", provider.name, model)
			if err != nil {
				t.Fatal(err)
			}
			chunks := make(chan ChatChunk, 8)
			go provider.readStream(t.Context(), io.NopCloser(strings.NewReader(sse.String())), model, chunks)
			var final ChatChunk
			for chunk := range chunks {
				chunk, events, err := stream.Consume(chunk)
				if err != nil {
					t.Fatal(err)
				}
				if chunk.Err != nil {
					t.Fatalf("stream failed at sequence %d, usage known=%t: %v", events[len(events)-1].Sequence, chunk.Usage != nil, chunk.Err)
				}
				if chunk.Text != "" {
					t.Fatal("private thinking became public text")
				}
				if chunk.Done {
					final = chunk
				}
			}
			if final.Usage == nil || final.Usage.InputTokens != 12 || final.Usage.OutputTokens != 25020 ||
				final.FinishReason != FinishReasonToolCalls || len(final.ToolCalls) != 1 || string(final.ToolCalls[0].Arguments) != `{"ok":true}` {
				t.Fatal("missing or altered terminal receipt or tool call")
			}
			if final.Replay == nil || len(final.Replay.parts) != 2 {
				t.Fatal("missing signed replay")
			}
			assertAnthropicReplayPrivate(t, final)
			var block anthropicReplayBlock
			if err := json.Unmarshal(final.Replay.parts[0].Opaque, &block); err != nil || block.Thinking == nil ||
				*block.Thinking != thinking || block.Signature == nil || *block.Signature != "private-signature" {
				t.Fatal("private thinking or signature changed")
			}
		})
	}
}

func TestAnthropicFragmentedThinkingStillBoundsReplay(t *testing.T) {
	var builder anthropicReplayBuilder
	if err := builder.startBlock(0, json.RawMessage(`{"type":"thinking","thinking":""}`)); err != nil {
		t.Fatal(err)
	}
	text := strings.Repeat("x", MaxProviderReplayBytes/2+1)
	delta := json.RawMessage(`{"type":"thinking_delta","thinking":"` + text + `"}`)
	if err := builder.appendDelta(0, delta); err != nil {
		t.Fatal(err)
	}
	if err := builder.appendDelta(0, delta); err == nil || *builder.blocks[0].block.Thinking != text {
		t.Fatal("aggregate private content exceeded its bound or modified the accepted prefix")
	}
}
