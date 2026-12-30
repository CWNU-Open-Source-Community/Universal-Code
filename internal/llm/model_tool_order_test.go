package llm

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestMessagesRedactionPreservesToolOrderWithoutChangingReplayDigests(t *testing.T) {
	const generated = `{"version":"v1","path":"scene.svg","edits":[{"old":"<svg>","new":"<svg id=\"a\">"}],"content":"文","count":9007199254740993}`
	const reordered = `{"edits":[{"new":"<svg id=\"a\">","old":"<svg>"}],"path":"scene.svg","version":"v1","count":9007199254740993,"content":"文"}`
	request := func(raw string, transport string) (json.RawMessage, error) {
		input := ChatRequest{Metadata: map[string]string{"harness_transport": transport}, Messages: []Message{{Role: "assistant", ToolCalls: []ToolCall{{ID: "call", Name: "workspace_change", Arguments: json.RawMessage(raw)}}}}}
		safe, err := redactRequest(input)
		if err != nil {
			return nil, err
		}
		return safe.Messages[0].ToolCalls[0].Arguments, nil
	}
	got, err := request(generated, HarnessTransportAnthropicMessages)
	if err != nil || string(got) != generated {
		t.Fatalf("generated tool order lost: %s %v", got, err)
	}
	first, err := replayPayloadDigest(got)
	if err != nil {
		t.Fatal(err)
	}
	second, err := replayPayloadDigest(json.RawMessage(reordered))
	if err != nil || first != second {
		t.Fatalf("canonical replay digest changed: %v", err)
	}
	old, err := request(generated, "")
	if err != nil || bytes.Equal(got, old) {
		t.Fatalf("unrelated transport changed: %v", err)
	}
	const secret = `{"z":[{"details":"password=example-never-send"}],"a":1}`
	for _, transport := range []string{HarnessTransportAnthropicMessages, HarnessTransportOpenAIResponses, HarnessTransportOpenAIChatCompletions} {
		if replayed, err := request(generated, transport); err != nil || string(replayed) != generated {
			t.Fatalf("%s changed generated arguments: %s, %v", transport, replayed, err)
		}
		filtered, err := request(secret, transport)
		if err != nil || bytes.Contains(filtered, []byte("example-never-send")) || !bytes.Contains(filtered, []byte("REDACTED")) {
			t.Fatalf("%s: nested data escaped redaction: %v", transport, err)
		}
		for _, malformed := range []string{`{"path":"secret","p\u0061th":"x"}`, `{"value":"ok"}{}`} {
			if _, err := request(malformed, transport); err == nil {
				t.Fatalf("%s: unsafe raw JSON round-tripped", transport)
			}
		}
	}
}

func TestFileChangeRedactionDoesNotInflateHTMLBeyondWireBounds(t *testing.T) {
	prefix := `{"action":"create","path":"file.html","content":"`
	body := strings.Repeat("<g>图</g>", 14400) + "\u2028\u2029" + `\\u2028`
	raw := json.RawMessage(prefix + body + `"}`)
	canonical, err := redactModelJSON(raw)
	if err != nil || len(canonical) <= MaxProviderToolPayloadSize || len(raw) > MaxProviderToolPayloadSize {
		t.Fatalf("invalid large HTML fixture: %v", err)
	}
	for _, transport := range []string{"", HarnessTransportAnthropicMessages} {
		project := func(payload json.RawMessage) json.RawMessage {
			msg := Message{Role: "assistant", ToolCalls: []ToolCall{{ID: "call", Name: "workspace_change", Arguments: payload}}}
			safe, err := redactRequest(ChatRequest{Metadata: map[string]string{"harness_transport": transport}, Messages: []Message{msg}})
			if err != nil {
				t.Fatal(err)
			}
			return safe.Messages[0].ToolCalls[0].Arguments
		}
		next := project(raw)
		if !bytes.Equal(next, raw) || !bytes.Equal(next, project(next)) {
			t.Fatal("valid file failed repeated request normalization")
		}
		secret := json.RawMessage(prefix + body + `","nested":{"x":"password=example-never-send"}}`)
		if bytes.Contains(project(secret), []byte("example-never-send")) {
			t.Fatal("changed payload bypassed redaction")
		}
	}
}
