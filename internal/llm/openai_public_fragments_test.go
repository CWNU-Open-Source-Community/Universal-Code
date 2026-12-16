package llm

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func htmlStreamFragments(tool, fine bool) []string {
	start, end := "<!doctype html><body>", "</body>"
	if tool {
		start = `{"version":"agent-code-tools.v1","action":"create","path":"demo.html","expected_sha256":"missing","content":"` + start
		end += `"}`
	}
	if !fine {
		return []string{start, strings.Repeat("<p>图</p>", 6200), end}
	}
	parts := []string{start}
	for range 6200 {
		parts = append(parts, "<p>", "图", "</p>")
	}
	return append(parts, end)
}

func checkHTMLStream(t *testing.T, chunks <-chan ChatChunk, parts []string, tool, late bool) {
	t.Helper()
	stream, err := NewItemStreamAccumulator("local", "fixture", "model")
	if err != nil {
		t.Fatal(err)
	}
	want := strings.Join(parts, "")
	var output strings.Builder
	var first int
	var progress bool
	var final ChatChunk
	for chunk := range chunks {
		if chunk.Err != nil {
			t.Fatal(chunk.Err)
		}
		if len(chunk.Events) > MaxItemStreamEvents-stream.Sequence() {
			t.Fatalf("%d fragments exceeded %d public events", len(parts), MaxItemStreamEvents)
		}
		normalized, events, err := stream.Consume(chunk)
		if err != nil {
			t.Fatal(err)
		}
		for _, event := range events {
			if tool && event.TextDelta != "" || !tool && event.ArgumentDelta != "" {
				t.Fatal("text and tool arguments were mixed")
			}
			output.WriteString(event.ArgumentDelta)
		}
		output.WriteString(normalized.Text)
		if first == 0 {
			first = output.Len()
		}
		if output.Len() > first && output.Len() < len(want) {
			progress = true
		}
		final = normalized
	}
	t.Logf("%d fragments, %d bytes, %d events", len(parts), len(want), stream.Sequence())
	if !late && (first != len(parts[0]) || !progress) || late && first != len(want) {
		t.Fatal("unexpected first update or missing intermediate progress")
	}
	if output.String() != want || !final.Done || final.Usage == nil || final.Usage.TotalTokens != 18007 {
		t.Fatal("output, completion or usage changed")
	}
	if tool && (len(final.ToolCalls) != 1 || final.ToolCalls[0].ID != "write" || string(final.ToolCalls[0].Arguments) != want) ||
		!tool && len(final.ToolCalls) != 0 {
		t.Fatal("fragmented output changed the completed call")
	}
}

func TestOpenAIFragmentedPublicOutput(t *testing.T) {
	for _, tc := range []struct {
		name       string
		tool, late bool
	}{
		{"text", false, false},
		{"tool", true, false},
		{"late_identity", true, true},
	} {
		for _, fine := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/fine-%t", tc.name, fine), func(t *testing.T) {
				parts := htmlStreamFragments(tc.tool, fine)
				var sse strings.Builder
				finish := "stop"
				for i, part := range parts {
					delta := fmt.Sprintf(`{"content":%q}`, part)
					if tc.tool {
						finish = "tool_calls"
						var id, name string
						if !tc.late && i == 0 || tc.late && i == len(parts)-1 {
							id, name = `"id":"write","type":"function",`, `"name":"workspace_change",`
						}
						delta = fmt.Sprintf(`{"tool_calls":[{"index":0,%s"function":{%s"arguments":%q}}]}`, id, name, part)
					}
					sse.WriteString(chatFixtureDelta(delta))
				}
				sse.WriteString(chatFixtureFinish(finish) + "data: [DONE]\n\n")
				p := &OpenAICompatibleProvider{name: "fixture", baseURL: "https://example.invalid"}
				chunks := make(chan ChatChunk, 8)
				go p.readStream(t.Context(), io.NopCloser(strings.NewReader(sse.String())), "model", chunks)
				checkHTMLStream(t, chunks, parts, tc.tool, tc.late)
			})
		}
	}
}

func chatFixtureDelta(delta string) string {
	return `data: {"id":"response","model":"model","choices":[{"index":0,"delta":` + delta + `}]}` + "\n\n"
}

func chatFixtureFinish(reason string) string {
	return fmt.Sprintf(`data: {"id":"response","model":"model","choices":[{"index":0,"delta":{},"finish_reason":%q}],"usage":{"prompt_tokens":7,"completion_tokens":18000,"total_tokens":18007}}`+"\n\n", reason)
}

func TestOpenAIFragmentedToolFailureBoundaries(t *testing.T) {
	start := chatFixtureDelta(`{"tool_calls":[{"index":0,"id":"read","function":{"name":"read_file","arguments":"{"}}]}`)
	start += chatFixtureDelta(`{"tool_calls":[{"index":0,"function":{"arguments":"\"path\":"}}]}`)
	start += chatFixtureDelta(`{"tool_calls":[{"index":0,"function":{"arguments":"\"private\""}}]}`)
	const done = "data: [DONE]\n\n"
	invalid := chatFixtureDelta(`{"tool_calls":[{"index":0,"function":{"arguments":",}"}}]}`)
	duplicate := chatFixtureDelta(`{"tool_calls":[{"index":0,"function":{"arguments":",\"path\":\"twice\"}"}}]}`)
	conflict := chatFixtureDelta(`{"content":"private","tool_calls":[{"index":0,"id":"other"}]}`)
	for _, tc := range []struct {
		name, suffix string
		reason       ProviderFailureReason
		receipt      bool
	}{
		{"invalid_args", invalid + chatFixtureFinish("tool_calls") + done, ProviderFailureProtocolIncompatible, true},
		{"duplicate_path", duplicate + chatFixtureFinish("tool_calls") + done, ProviderFailureProtocolIncompatible, true},
		{"length", chatFixtureFinish("length") + done, ProviderFailureOutputLimit, true},
		{"identity_conflict", conflict, ProviderFailureProtocolIncompatible, false},
		{"eof", "", ProviderFailureProtocolIncompatible, false},
		{"missing_done", chatFixtureFinish("tool_calls"), ProviderFailureProtocolIncompatible, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := &OpenAICompatibleProvider{name: "fixture", baseURL: "https://example.invalid"}
			chunks := make(chan ChatChunk, 8)
			go p.readStream(t.Context(), io.NopCloser(strings.NewReader(start+tc.suffix)), "model", chunks)
			stream, err := NewItemStreamAccumulator("local", p.name, "model")
			if err != nil {
				t.Fatal(err)
			}
			var terminal ChatChunk
			for chunk := range chunks {
				normalized, events, err := stream.Consume(chunk)
				if err != nil {
					t.Fatal(err)
				}
				if normalized.Done || normalized.Replay != nil || len(normalized.ToolCalls) != 0 || normalized.Text != "" {
					t.Fatal("failed call exposed accepted output")
				}
				for _, event := range events {
					if event.CompletedCall != nil || event.Usage != nil || event.Type == StreamToolCallCompleted {
						t.Fatal("invalid argument completed a call or put usage on a failure event")
					}
				}
				terminal = normalized
			}
			if terminal.Err == nil || ProviderErrorReason(terminal.Err) != tc.reason || (terminal.Usage != nil) != tc.receipt ||
				tc.receipt && terminal.Usage.TotalTokens != 18007 || strings.Contains(terminal.Err.Error(), "private") {
				t.Fatal("wrong failure, private diagnostics or invalid receipt")
			}
		})
	}
}

func TestOpenAIFragmentedNativeReplay(t *testing.T) {
	for _, tc := range []struct{ name, endpoint, model, message, tool string }{
		{"gemini", geminiTestEndpoint, geminiTestModel, "", `"extra_content":{"google":{"thought_signature":"private-signature"}},`},
		{"kimi", kimiReplayTestEndpoint, "kimi-k3", `"reasoning_content":"private-reasoning",`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := chatFixtureDelta(`{`+tc.message+`"content":"第"}`) + chatFixtureDelta(`{"content":"二"}`) + chatFixtureDelta(`{"content":"段"}`)
			body += chatFixtureDelta(`{"tool_calls":[{"index":0,"id":"read",` + tc.tool + `"function":{"name":"read_file","arguments":"{"}}]}`)
			body += chatFixtureDelta(`{"tool_calls":[{"index":0,"function":{"arguments":"\"path\":"}}]}`)
			body += chatFixtureDelta(`{"tool_calls":[{"index":0,"function":{"arguments":"\"a\"}"}}]}`)
			body += chatFixtureFinish("tool_calls") + "data: [DONE]\n\n"
			p := &OpenAICompatibleProvider{name: "fixture", baseURL: tc.endpoint}
			chunks := make(chan ChatChunk, 8)
			go p.readStream(t.Context(), io.NopCloser(strings.NewReader(body)), "model", chunks, tc.model)
			stream, err := NewItemStreamAccumulator("local", p.name, "model")
			if err != nil {
				t.Fatal(err)
			}
			var text, args strings.Builder
			var final ChatChunk
			for chunk := range chunks {
				if chunk.Err != nil {
					t.Fatal(chunk.Err)
				}
				normalized, events, err := stream.Consume(chunk)
				if err != nil {
					t.Fatal(err)
				}
				for _, event := range events {
					if event.Type == StreamToolCallStarted && text.String() != "第二段" {
						t.Fatal("tool started before pending text")
					}
					text.WriteString(event.TextDelta)
					args.WriteString(event.ArgumentDelta)
				}
				final = normalized
			}
			if !final.Done || text.String() != "第二段" || args.String() != `{"path":"a"}` || final.Replay == nil ||
				final.Replay.AssistantText() != text.String() || final.Replay.ValidateToolCalls(final.ToolCalls) != nil {
				t.Fatal("public fragments and private replay disagree")
			}
			raw, err := final.Replay.EncodeForStore()
			if err != nil || strings.Count(string(raw), "private-") != 1 {
				t.Fatal("private data missing or duplicated")
			}
		})
	}
}
