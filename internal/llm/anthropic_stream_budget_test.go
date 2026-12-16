package llm

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

// Builder tests only need the error. The stream also uses the decoded value.
func (b *anthropicReplayBuilder) appendDelta(index int, raw json.RawMessage) error {
	var delta anthropicReplayDelta
	return b.consumeDelta(index, raw, &delta)
}

func anthropicBudgetStream(t *testing.T, frames []string) []ChatChunk {
	t.Helper()
	stream, err := NewItemStreamAccumulator("local", "fixture", "model")
	if err != nil {
		t.Fatal(err)
	}
	chunks := make(chan ChatChunk, 8)
	provider := &AnthropicCompatibleProvider{name: "fixture", baseURL: "https://example.invalid"}
	raw := "data: " + strings.Join(frames, "\n\ndata: ") + "\n\n"
	go provider.readStream(t.Context(), io.NopCloser(strings.NewReader(raw)), "model", chunks)
	var result []ChatChunk
	for chunk := range chunks {
		normalized, _, err := stream.Consume(chunk)
		if err != nil {
			t.Fatal(err)
		}
		assertAnthropicReplayPrivate(t, normalized)
		result = append(result, normalized)
	}
	if len(result) == 0 {
		t.Fatal("stream produced no events")
	}
	return result
}

func TestAnthropicPrivateOnlyStreamTerminal(t *testing.T) {
	for _, tc := range []struct {
		name, stop        string
		fragments         int
		reported, stopped bool
		reason            ProviderFailureReason
		receipt           bool
	}{
		{"private limit", "max_tokens", 59987, true, true, ProviderFailureOutputLimit, true},
		{"limit without output receipt", "max_tokens", 1, false, true, ProviderFailureOutputLimit, false},
		{"private only is not success", "end_turn", 1, true, true, ProviderFailureProtocolIncompatible, true},
		{"empty response", "max_tokens", 0, false, true, ProviderFailureProtocolIncompatible, false},
		{"missing stop", "max_tokens", 1, true, false, ProviderFailureProtocolIncompatible, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := []string{`{"type":"message_start","message":{"id":"msg","model":"model","usage":{"input_tokens":7,"output_tokens":0}}}`}
			if tc.fragments > 0 {
				frames = append(frames, `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"private-thinking"}}`)
				for range tc.fragments {
					frames = append(frames, `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"字"}}`)
				}
				frames = append(frames,
					`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"private-signature"}}`,
					`{"type":"content_block_stop","index":0}`)
			}
			usage := ""
			if tc.reported {
				usage = `,"usage":{"output_tokens":60000}`
			}
			frames = append(frames, `{"type":"message_delta","delta":{"stop_reason":"`+tc.stop+`"}`+usage+`}`)
			if tc.stopped {
				frames = append(frames, `{"type":"message_stop"}`)
			}
			chunks := anthropicBudgetStream(t, frames)
			for _, chunk := range chunks {
				if chunk.Done || chunk.Text != "" || len(chunk.ToolCalls) != 0 || chunk.Replay != nil {
					t.Fatal("private response produced output or authorized a tool")
				}
			}
			final := chunks[len(chunks)-1]
			if len(final.Events) != 1 || final.Events[0].Sequence != 2 || final.Events[0].Type != StreamResponseFailed ||
				ProviderErrorReason(final.Err) != tc.reason || (tc.reason == ProviderFailureOutputLimit && final.FinishReason != FinishReasonLength) {
				t.Fatalf("wrong private terminal: reason=%q finish=%q", ProviderErrorReason(final.Err), final.FinishReason)
			}
			if (final.Usage != nil) != tc.receipt || (tc.receipt && final.Usage.TotalTokens != 60007) {
				t.Fatal("expected only explicitly reported terminal usage")
			}
		})
	}
}

func TestAnthropicRejectedToolTerminalUsage(t *testing.T) {
	for _, tc := range []struct {
		name                       string
		reported, stopped, receipt bool
	}{
		{"reported", true, true, true},
		{"no terminal usage", false, true, false},
		{"missing stop", true, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			frames := []string{
				`{"type":"message_start","message":{"model":"model","usage":{"input_tokens":5,"output_tokens":0}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"write","name":"workspace_change","input":{}}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{\"path\":\"a\","}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"\"path\":\"sensitive-argument\"}"}}`,
				`{"type":"content_block_stop","index":0}`,
			}
			usage := ""
			if tc.reported {
				usage = `,"usage":{"output_tokens":4}`
			}
			frames = append(frames, `{"type":"message_delta","delta":{"stop_reason":"tool_use"}`+usage+`}`)
			if tc.stopped {
				frames = append(frames, `{"type":"message_stop"}`)
			}
			chunks := anthropicBudgetStream(t, frames)
			final := chunks[len(chunks)-1]
			var failure *ProviderError
			if !errors.As(final.Err, &failure) || failure.Cause != nil || strings.Contains(failure.Error(), "sensitive-argument") ||
				ProviderErrorReason(failure) != ProviderFailureProtocolIncompatible || final.Done || len(final.ToolCalls) != 0 || final.Replay != nil ||
				len(final.Events) != 1 || final.Events[0].Type != StreamResponseFailed || final.Events[0].Usage != nil {
				t.Fatal("invalid tool input escaped the failed terminal")
			}
			if (final.Usage != nil) != tc.receipt || (tc.receipt && final.Usage.TotalTokens != 9) {
				t.Fatal("expected usage only after an explicit receipt and message_stop")
			}
		})
	}
}

func TestAnthropicStreamReplayLimitAndProtocolErrors(t *testing.T) {
	for _, tc := range []struct {
		name, delta       string
		reason            ProviderFailureReason
		reported, receipt bool
	}{
		{"retained bytes", strings.Repeat("r", MaxProviderReplayBytes/2+1), ProviderFailureReplayLimit, true, false},
		{"escaped private block", strings.Repeat("<", MaxProviderReplayBytes/12+1), ProviderFailureReplayLimit, true, true},
		{"storage envelope", strings.Repeat("x", MaxProviderReplayBytes/2-128), ProviderFailureReplayLimit, true, true},
		{"no final usage", strings.Repeat("&", MaxProviderReplayBytes/12+1), ProviderFailureReplayLimit, false, false},
		{"malformed delta", `private-thinking","extra":"private-signature`, ProviderFailureProtocolIncompatible, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			// Keep '<' and '&' literal on the wire. Go's storage encoder
			// expands them, so the final bytes can independently exceed 1 MiB.
			delta := `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"` + tc.delta + `"}}`
			usage := ""
			if tc.reported {
				usage = `,"usage":{"output_tokens":10}`
			}
			frames := []string{
				`{"type":"message_start","message":{"id":"msg_fixture","model":"model","usage":{"input_tokens":7}}}`,
				`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
				delta, delta,
				`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"private-signature"}}`,
				`{"type":"content_block_stop","index":0}`,
				`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call","name":"echo","input":{}}}`,
				`{"type":"content_block_stop","index":1}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"}` + usage + `}`,
				`{"type":"message_stop"}`,
			}
			chunks := anthropicBudgetStream(t, frames)
			for _, chunk := range chunks {
				if chunk.Text != "" || chunk.Done || chunk.Replay != nil || len(chunk.ToolCalls) != 0 {
					t.Fatal("failed replay released output or an executable call")
				}
			}
			final := chunks[len(chunks)-1]
			var failure *ProviderError
			if !errors.As(final.Err, &failure) || failure.Cause != nil || failure.Kind != OutcomeInvalidResponse ||
				failure.Reason != tc.reason || len(final.Events) != 1 || final.Events[0].Type != StreamResponseFailed {
				t.Fatal("expected a content-free failed terminal with the correct classification")
			}
			if (final.Usage != nil) != tc.receipt || (tc.receipt && final.Usage.TotalTokens != 17) {
				t.Fatal("usage was invented before the terminal or lost after a valid receipt")
			}
		})
	}
}

func TestAnthropicInterleavedPublicBlocksPreserveOrderAndCallIdentity(t *testing.T) {
	text := func(index int, value string) string {
		return fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"text_delta","text":%q}}`, index, value)
	}
	arg := func(index int, value string) string {
		return fmt.Sprintf(`{"type":"content_block_delta","index":%d,"delta":{"type":"input_json_delta","partial_json":%q}}`, index, value)
	}
	chunks := anthropicBudgetStream(t, []string{
		`{"type":"message_start","message":{"model":"model","usage":{"input_tokens":2}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"A"}}`,
		text(0, "B"), text(0, "C"),
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":"D"}}`,
		text(1, "E"), text(1, "F"), text(0, "G"), text(1, "H"),
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"first","name":"echo","input":{}}}`,
		`{"type":"content_block_start","index":3,"content_block":{"type":"tool_use","id":"second","name":"echo","input":{}}}`,
		arg(2, `{`), arg(3, `{`), arg(2, `"key":`), arg(3, `"key":`),
		arg(2, `"甲"`), arg(3, `"乙"`), text(0, "I"), arg(3, `}`), arg(2, `}`),
		`{"type":"content_block_stop","index":2}`,
		`{"type":"content_block_stop","index":3}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}`,
		`{"type":"message_stop"}`,
	})
	var public string
	arguments := make(map[string]string)
	for _, chunk := range chunks {
		public += chunk.Text
		for _, event := range chunk.Events {
			if event.Type == StreamToolArgumentDelta {
				arguments[event.CallID] += event.ArgumentDelta
			}
		}
	}
	final := chunks[len(chunks)-1]
	if !final.Done || public != "ABCDEFGHI" || len(final.ToolCalls) != 2 || len(arguments) != 2 {
		t.Fatal("interleaved blocks changed text order or completion")
	}
	for _, call := range final.ToolCalls {
		want := map[string]string{"first": `{"key":"甲"}`, "second": `{"key":"乙"}`}[call.ID]
		if want == "" || arguments[call.StreamCallID] != want || string(call.Arguments) != want {
			t.Fatal("an argument delta changed its call binding")
		}
	}
}

func TestAnthropicEmptySignatureDeltaCannotAuthorizeTool(t *testing.T) {
	chunks := anthropicBudgetStream(t, []string{
		`{"type":"message_start","message":{"id":"msg","model":"model","usage":{"input_tokens":2}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"private-thinking"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":""}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"call","name":"echo","input":{}}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":20}}`,
		`{"type":"message_stop"}`,
	})
	final := chunks[len(chunks)-1]
	if final.Done || final.Replay != nil || len(final.ToolCalls) != 0 || ProviderErrorReason(final.Err) != ProviderFailureProtocolIncompatible {
		t.Fatal("empty signature authorized replay or tool execution")
	}
}

func TestAnthropicReplayCountsDecodedInitialAndDeltaContent(t *testing.T) {
	// Each frame fits, but their combined wire escapes exceed the storage limit.
	const count = MaxProviderReplayBytes/12 + 1
	escaped := strings.Repeat(`\u0061`, count)
	b := anthropicReplayBuilder{responseID: "msg_escaped"}
	if err := b.startBlock(0, json.RawMessage(`{"type":"thinking","thinking":"`+escaped+`"}`)); err != nil {
		t.Fatal(err)
	}
	if err := b.appendDelta(0, json.RawMessage(`{"type":"thinking_delta","thinking":"`+escaped+`"}`)); err != nil {
		t.Fatal(err)
	}
	if err := b.appendDelta(0, json.RawMessage(`{"type":"signature_delta","signature":"signed"}`)); err != nil {
		t.Fatal(err)
	}
	if err := b.endBlock(0); err != nil {
		t.Fatal(err)
	}
	if *b.blocks[0].block.Thinking != strings.Repeat("a", count*2) {
		t.Fatal("initial content and delta did not round-trip")
	}
	if _, err := b.finish("fixture", "model", strings.Repeat("a", 64), nil); err != nil {
		t.Fatal(err)
	}
}

func TestAnthropicStreamEmptyDeltasAreBounded(t *testing.T) {
	var builder anthropicReplayBuilder
	if err := builder.startBlock(0, json.RawMessage(`{"type":"thinking","thinking":"initial"}`)); err != nil {
		t.Fatal(err)
	}
	empty := json.RawMessage(`{"type":"thinking_delta","thinking":` + strings.Repeat(" ", MaxProviderReplayBytes/2) + `""}`)
	if err := builder.appendDelta(0, empty); err != nil {
		t.Fatal(err)
	}
	if err := builder.appendDelta(0, empty); err == nil || errors.Is(err, errProviderReplayLimit) {
		t.Fatal("unbounded empty deltas or misleading retained-content error")
	}
	if *builder.blocks[0].block.Thinking != "initial" {
		t.Fatal("empty delta changed the initial content")
	}
}

func TestAnthropicStreamPublicAndToolByteLimits(t *testing.T) {
	toolInput := `{"x":"` + strings.Repeat("x", MaxProviderToolPayloadSize-len(`{"x":""}`)) + `"}`
	for _, tc := range []struct {
		start, format, value string
	}{
		{`{"type":"text","text":"a"}`, `{"type":"text_delta","text":%q}`, strings.Repeat("x", MaxModelOutputBytes-1)},
		{`{"type":"tool_use","id":"call","name":"echo","input":{}}`, `{"type":"input_json_delta","partial_json":%q}`, toolInput},
	} {
		var b anthropicReplayBuilder
		if err := b.startBlock(0, json.RawMessage(tc.start)); err != nil {
			t.Fatal(err)
		}
		if err := b.appendDelta(0, json.RawMessage(fmt.Sprintf(tc.format, tc.value))); err != nil {
			t.Fatal(err)
		}
		if err := b.appendDelta(0, json.RawMessage(fmt.Sprintf(tc.format, "x"))); err == nil || errors.Is(err, errProviderReplayLimit) {
			t.Fatal("text or tool input limit was bypassed or misclassified")
		}
		if err := b.endBlock(0); err != nil {
			t.Fatal(err)
		}
		block := b.blocks[0].block
		if block.Type == "text" && *block.Text != "a"+tc.value || block.Type == "tool_use" && string(block.Input) != tc.value {
			t.Fatal("failed delta changed the accepted content")
		}
	}
}

type anthropicCancelReader struct {
	io.Reader
	cancel context.CancelFunc
}

func (r anthropicCancelReader) Read(p []byte) (int, error) {
	r.cancel()
	return r.Reader.Read(p)
}

func TestAnthropicStreamStopsBetweenPrivateDeltasOnCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	start := "data: " + `{"type":"message_start","message":{"model":"model","usage":{"input_tokens":1}}}` + "\n\n" +
		"data: " + `{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}` + "\n\n"
	delta := "data: " + `{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"x"}}` + "\n\n"
	tail := strings.NewReader(delta)
	body := io.MultiReader(strings.NewReader(start+delta), anthropicCancelReader{strings.NewReader(delta), cancel}, tail)
	chunks := make(chan ChatChunk, 8)
	provider := &AnthropicCompatibleProvider{name: "fixture", baseURL: "https://example.invalid"}
	provider.readStream(ctx, io.NopCloser(body), "model", chunks)
	if tail.Len() != len(delta) || len(chunks) != 1 {
		t.Fatal("cancelled stream kept consuming private deltas or produced extra chunks")
	}
}
