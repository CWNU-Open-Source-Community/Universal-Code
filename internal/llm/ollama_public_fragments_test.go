package llm

import (
	"fmt"
	"io"
	"strings"
	"testing"
)

func TestOllamaFragmentedPublicOutput(t *testing.T) {
	for _, fine := range []bool{false, true} {
		t.Run(fmt.Sprintf("fine-%t", fine), func(t *testing.T) {
			parts := htmlStreamFragments(false, fine)
			var body strings.Builder
			for _, part := range parts {
				fmt.Fprintf(&body, `{"model":"model","message":{"role":"assistant","content":%q},"done":false}`+"\n", part)
			}
			body.WriteString(`{"model":"model","done":true,"done_reason":"stop","prompt_eval_count":7,"eval_count":18000}` + "\n")
			p := &OllamaProvider{name: "fixture"}
			chunks := make(chan ChatChunk, 8)
			go p.readStream(t.Context(), io.NopCloser(strings.NewReader(body.String())), "model", 0, chunks)
			checkHTMLStream(t, chunks, parts, false, false)
		})
	}
}

func TestOllamaToolTerminalValidatesDecodedArguments(t *testing.T) {
	for _, tc := range []struct {
		name, arguments string
		valid, receipt  bool
	}{
		{"object", `{"path":"a"}`, true, true},
		{"encoded", `"{\"path\":\"a\"}"`, true, true},
		{"repeated", `{"path":"a","path":"b"}`, false, true},
		{"encoded_repeated", `"{\"path\":\"a\",\"path\":\"b\"}"`, false, true},
		{"encoded_truncated", `"{\"path\":"`, false, true},
		{"missing_receipt", `{"path":"a","path":"b"}`, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage := ""
			if tc.receipt {
				usage = `,"prompt_eval_count":2,"eval_count":3`
			}
			body := fmt.Sprintf(`{"model":"model","message":{"tool_calls":[{"function":{"name":"read_file","arguments":%s}}]},"done":true,"done_reason":"stop"%s}`+"\n", tc.arguments, usage)
			chunks := make(chan ChatChunk, 8)
			p := &OllamaProvider{name: "fixture"}
			p.readStream(t.Context(), io.NopCloser(strings.NewReader(body)), "model", 0, chunks)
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
				for _, event := range events {
					if !tc.valid && (event.CompletedCall != nil || event.Usage != nil) {
						t.Fatal("rejected tool had executable data or event usage")
					}
				}
				terminal = normalized
			}
			if terminal.Done != tc.valid || (terminal.Err == nil) != tc.valid || (terminal.Usage != nil) != tc.receipt || tc.receipt && terminal.Usage.TotalTokens != 5 {
				t.Fatal("validity or accounting changed")
			}
			if tc.valid && (len(terminal.ToolCalls) != 1 || string(terminal.ToolCalls[0].Arguments) != `{"path":"a"}`) ||
				!tc.valid && len(terminal.ToolCalls) != 0 {
				t.Fatal("wrong accepted tools")
			}
		})
	}
}
