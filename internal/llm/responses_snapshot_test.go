package llm

import (
	"encoding/json"
	"testing"
)

func TestResponsesSnapshotEmptyContentAndProtectedFields(t *testing.T) {
	for _, change := range []string{"identical", "empty", "summary order", "summary text", "ciphertext", "private text", "call id", "arguments", "tool name", "namespace", "order"} {
		t.Run(change, func(t *testing.T) {
			seq := reasoningStatusSequence(7, true)
			item := seq[2]["item"].(map[string]any)
			item["content"] = []any{}
			output := seq[5]["response"].(map[string]any)["output"].([]any)
			// The existing fixture shares the tool map, but real frames do not.
			tool := map[string]any{}
			for k, v := range output[1].(map[string]any) {
				tool[k] = v
			}
			output[1] = tool
			reason := output[0].(map[string]any)
			reason["content"] = []any{}
			valid := false
			switch change {
			case "identical":
				valid = true
			case "empty":
				delete(reason, "content")
				valid = true
			case "summary order":
				item["summary"] = json.RawMessage(`[{"type":"summary_text","text":"synthetic"}]`)
				reason["summary"] = json.RawMessage(`[{"text":"synthetic","type":"summary_text"}]`)
				valid = true
			case "summary text":
				reason["summary"] = []any{map[string]any{"type": "summary_text", "text": "changed"}}
			case "ciphertext":
				reason["encrypted_content"] = "changed"
			case "private text":
				reason["content"] = []any{map[string]any{"type": "reasoning_text", "text": "changed"}}
			case "call id":
				tool["call_id"] = "different"
			case "arguments":
				tool["arguments"] = `{"path":"changed"}`
			case "tool name":
				tool["name"] = "changed"
			case "namespace":
				tool["namespace"] = "changed"
			case "order":
				output[0], output[1] = output[1], output[0]
			}
			provider := newTestResponsesProvider(t, "https://example.invalid")
			s := responsesStreamState{provider: provider.Name(), selectedModel: "model-local", items: map[string]*responsesStreamItem{}, binding: provider.DescribeModelHarness("model-local").BindingDigest}
			stream, err := NewItemStreamAccumulator("local", s.provider, s.selectedModel)
			if err != nil {
				t.Fatal(err)
			}
			for i, event := range seq {
				c, done, err := s.consume(mustJSON(t, event))
				if err != nil {
					t.Fatalf("frame %d: %v", i, err)
				}
				if c == nil {
					continue
				}
				norm, _, err := stream.Consume(*c)
				if err != nil {
					t.Fatal(err)
				}
				if i == len(seq)-1 {
					if !done || norm.Usage == nil || norm.Usage.TotalTokens != 5 {
						t.Fatal("missing terminal receipt")
					}
					if valid {
						if !norm.Done || norm.Err != nil || len(norm.ToolCalls) != 1 || norm.Replay == nil || norm.Replay.ValidateToolCalls(norm.ToolCalls) != nil {
							t.Fatal("identical data was rejected")
						}
					} else if norm.Done || norm.Err == nil || norm.Replay != nil || len(norm.ToolCalls) != 0 || ProviderErrorKind(norm.Err) != OutcomeInvalidResponse {
						t.Fatal("changed terminal authorized output")
					}
				}
			}
			if !s.terminal {
				t.Fatal("completion did not close the stream")
			}
		})
	}
}

func TestResponsesSummaryRejectsAmbiguousFields(t *testing.T) {
	canonical := json.RawMessage(`[{"type":"summary_text","text":"kept"}]`)
	base := openAIResponsesOutputItem{ID: "r", Type: "reasoning", Summary: canonical}
	for name, raw := range map[string]string{
		"case collision": `[{"type":"summary_text","text":"changed","Text":"kept"}]`,
		"alias":          `[{"type":"summary_text","Text":"kept"}]`,
		"duplicate":      `[{"type":"summary_text","text":"changed","te\u0078t":"kept"}]`,
		"unknown":        `[{"type":"summary_text","text":"kept","extra":0}]`,
		"missing text":   `[{"type":"summary_text"}]`,
		"null text":      `[{"type":"summary_text","text":null}]`,
		"null item":      `[null]`,
	} {
		t.Run(name, func(t *testing.T) {
			changed := base
			changed.Summary = json.RawMessage(raw)
			bad := []openAIResponsesOutputItem{changed}
			valid := []openAIResponsesOutputItem{base}
			if responsesCompletedOutputEqual(valid, bad) || responsesCompletedOutputEqual(bad, valid) || responsesCompletedOutputEqual(bad, bad) {
				t.Error("invalid summary passed terminal comparison")
			}
			if _, err := responsesReplayParts(bad, false); err == nil {
				t.Error("invalid summary accepted for replay")
			}
		})
	}
}
