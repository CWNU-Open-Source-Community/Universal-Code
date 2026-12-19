package llm

import (
	"bufio"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

// Exercise the adapters through the actual HTTP streaming API. A gateway
// can legally use lone CR separators and a UTF-8 byte-order mark.
func TestProviderSSEWireFraming(t *testing.T) {
	for _, kind := range []string{"chat", "responses", "anthropic"} {
		for _, tc := range []struct{ name, sep, pre string }{
			{"lf", "\n", ""}, {"crlf", "\r\n", ""}, {"cr", "\r", ""}, {"bom", "\n", "\uFEFF"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				start, end, _ := sseBoundsFrames(kind)
				if kind == "chat" {
					start = "data: " + `{"model":"model-local","choices":[{"index":0,"delta":{"content":"bounded reply"},"finish_reason":"stop"}],"usage":{"prompt_tokens":2,"completion_tokens":3,"total_tokens":5}}` + "\n\n"
					end = "data: [DONE]\n\n"
				}
				server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					w.Header().Set("Content-Type", "text/event-stream")
					_, _ = io.WriteString(w, tc.pre+strings.ReplaceAll(start+end, "\n", tc.sep))
				}))
				defer server.Close()
				chunks, err := sseBoundsProvider(t, kind, server.URL).StreamChat(t.Context(), ChatRequest{Messages: []Message{{Role: "user", Content: "hello"}}})
				if err != nil {
					t.Fatal(err)
				}
				verifySSEBoundsResult(t, chunks, false)
			})
		}
	}
}

func TestProviderSSESeparatorsAcrossReads(t *testing.T) {
	input := "\uFEFFfirst\r\n\rsecond\n\uFEFFthird\rlast"
	scanner := bufio.NewScanner(iotest.OneByteReader(strings.NewReader(input)))
	var lines sseStreamLines
	scanner.Split(lines.split)
	var got []string
	var endings []bool
	for scanner.Scan() {
		got = append(got, scanner.Text())
		endings = append(endings, lines.terminated)
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []string{"first", "", "second", "\uFEFFthird", "last"}) || !slices.Equal(endings, []bool{true, true, true, true, false}) {
		t.Fatalf("lines=%q terminated=%v", got, endings)
	}
}
