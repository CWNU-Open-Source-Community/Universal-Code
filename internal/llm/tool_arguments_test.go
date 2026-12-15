package llm

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestNormalizeToolCallRejectsAmbiguousArguments(t *testing.T) {
	for _, arguments := range []string{
		`{"path":"a","path":"b"}`,
		`{"path":"a","p\u0061th":"b"}`,
		`{"a:b":1,"a:b" : 2}`,
		`{"a\"b":1,"a\"b":2}`,
		`{"":1,"":2}`,
		"{\"a\"\r\n :1,\"a\"\t:2}",
		`{"config":{"secret":"a","secret":"a"}}`,
		`{"edits":[{"name":"ok"},{"name":"a","name":"b"}]}`,
		`[{"😀":1,"\ud83d\ude00":2}]`,
		`{"path":"a","content":"` + strings.Repeat("x", 200000) + `","path":"b"}`,
	} {
		if !json.Valid([]byte(arguments)) {
			t.Fatal("expected syntactically valid JSON fixture")
		}
		call := ToolCall{ID: "call", Name: "workspace_change", Arguments: json.RawMessage(arguments)}
		if out, err := NormalizeToolCall(call); err == nil || len(out.Arguments) != 0 || strings.Contains(err.Error(), "secret") {
			t.Fatal("duplicate object member accepted or included in diagnostics")
		}
		if string(call.Arguments) != arguments {
			t.Fatal("rejected arguments were modified")
		}
	}
}

func TestNormalizeToolCallRetainsUnambiguousArguments(t *testing.T) {
	const object = `{"content":""}`
	for _, arguments := range []string{
		`{"edits":[{"path":"a"},{"path":"b"}],"path":"c"}`,
		`{"x":1,"X":2,"text":"\"x\":{},\"x\":[]"}`,
		`{"a:b":"a:b","quote\"":"foo: bar","url":"https://example.invalid"}`,
		`{"number":1e10000,"nested":[null,true,false,0]}`,
		strings.Repeat("[", 100) + `{"a":"图"}` + strings.Repeat("]", 100),
		`{"many":[` + strings.Repeat("0,", 100001) + "0]}",
		`{"content":"` + strings.Repeat("x", MaxProviderToolPayloadSize-len(object)) + `"}`,
	} {
		call, err := NormalizeToolCall(ToolCall{ID: "call", Name: "workspace_change", Arguments: json.RawMessage(arguments)})
		if err != nil || string(call.Arguments) != arguments {
			t.Fatalf("%d-byte valid tool arguments changed: %v", len(arguments), err)
		}
	}
}

func BenchmarkNormalizeToolCallArguments(b *testing.B) {
	for _, tc := range []struct {
		name, data string
	}{
		{"html", `{"path":"demo.html","content":"` + strings.Repeat("<p>图</p>", 6200) + `"}`},
		{"html_attributes", `{"path":"demo.html","content":"` + strings.Repeat(`<p style=\"color:red\">图</p>`, 2200) + `"}`},
		{"large_array", `{"many":[` + strings.Repeat("0,", 100001) + "0]}"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			call := ToolCall{ID: "call", Name: "workspace_change", Arguments: json.RawMessage(tc.data)}
			b.SetBytes(int64(len(call.Arguments)))
			b.ReportAllocs()
			for b.Loop() {
				if _, err := NormalizeToolCall(call); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func TestToolArgumentsKeepNativeReplayLimitsSeparate(t *testing.T) {
	nested := func(depth int) string {
		return strings.Repeat("[", depth-1) + `{"p\u0061th":0}` + strings.Repeat("]", depth-1)
	}
	for _, tc := range []struct {
		value         string
		replayAllowed bool
	}{
		{nested(64), true},
		{nested(65), false},
		{"[" + strings.Repeat("0,", 99998) + "0]", true},
		{"[" + strings.Repeat("0,", 99999) + "0]", false},
	} {
		decoder := json.NewDecoder(strings.NewReader(tc.value))
		decoder.UseNumber()
		nodes := 0
		if (validateAnthropicReplayJSONValue(decoder, 0, &nodes) == nil) != tc.replayAllowed || !validToolArguments([]byte(tc.value)) {
			t.Fatalf("wrong structural limit for %d-byte payload", len(tc.value))
		}
	}
}

func FuzzToolArgumentKeyCheck(f *testing.F) {
	for _, raw := range []string{
		`{"path":"a","path":"b"}`,
		`{"path":"a","p\u0061th":"b"}`,
		`{"a:b":1,"a:b":2}`,
		`{"x":"foo\":bar","object":{"x":"a"}}`,
		`{"content":"<p style=\"color:red\">图</p>","path":"a"}`,
		`[{"a":"a"},{"a":true}]`,
	} {
		f.Add(raw)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		data := []byte(raw)
		if len(data) > MaxProviderToolPayloadSize || !json.Valid(data) {
			return
		}
		decoder := json.NewDecoder(strings.NewReader(raw))
		decoder.UseNumber()
		if validToolArguments(data) != (utf8.Valid(data) && uniqueJSONValue(decoder, 0, nil)) {
			t.Fatal("fast key check and scoped JSON traversal disagree")
		}
	})
}
