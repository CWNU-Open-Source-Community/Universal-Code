package llm

import (
	"strings"
	"testing"
)

func TestResponsesStreamMetadata(t *testing.T) {
	const start = `{"type":"response.created","response":{"id":"resp_a","object":"response","status":"in_progress","model":"model-a"}}`
	const metadata = `{"type":"response.metadata","response_id":"resp_a","sequence_number":4,"metadata":{"trace":"private-metadata"}}`
	newState := func(t *testing.T) *responsesStreamState {
		t.Helper()
		s := &responsesStreamState{provider: "custom", selectedModel: "model-a", items: map[string]*responsesStreamItem{}}
		if _, _, err := s.consume([]byte(start)); err != nil {
			t.Fatal(err)
		}
		return s
	}
	s := newState(t)
	if chunk, done, err := s.consume([]byte(metadata)); err != nil || done || chunk != nil || s.terminal || s.publicItems != 0 {
		t.Fatalf("inert metadata changed the response: chunk=%v done=%t err=%v", chunk, done, err)
	}
	for _, e := range []string{
		`{"type":"response.output_item.added","item":{"type":"message","id":"msg_a","role":"assistant","status":"in_progress"}}`,
		`{"type":"response.output_text.delta","item_id":"msg_a","delta":"OK"}`,
		`{"type":"response.output_item.done","item":{"type":"message","id":"msg_a","role":"assistant","status":"completed","content":[{"type":"output_text","text":"OK"}]}}`,
		`{"type":"response.completed","response":{"id":"resp_a","object":"response","status":"completed","model":"model-a","usage":{"input_tokens":5,"output_tokens":1,"total_tokens":6}}}`,
	} {
		if _, _, err := s.consume([]byte(e)); err != nil {
			t.Fatal(err)
		}
	}
	if !s.terminal || s.publicItems != 1 {
		t.Fatal("missing real completion")
	}
	for name, test := range map[string]struct {
		s     *responsesStreamState
		event string
	}{
		"early":      {&responsesStreamState{}, metadata},
		"late":       {s, metadata},
		"foreign":    {newState(t), strings.Replace(metadata, "resp_a", "resp_b", 1)},
		"missing":    {newState(t), `{"type":"response.metadata","response_id":"resp_a"}`},
		"null":       {newState(t), `{"type":"response.metadata","response_id":"resp_a","metadata":null}`},
		"not-object": {newState(t), `{"type":"response.metadata","response_id":"resp_a","metadata":[]}`},
		"mixed":      {newState(t), strings.Replace(metadata, `"metadata":`, `"delta":"oops","metadata":`, 1)},
		"unknown":    {newState(t), strings.Replace(metadata, "response.metadata", "response.other", 1)},
	} {
		if chunk, done, err := test.s.consume([]byte(test.event)); err == nil || chunk != nil || done || strings.Contains(err.Error(), "private-metadata") {
			t.Errorf("%s metadata accepted or disclosed", name)
		}
	}
}

func TestResponsesFailureRequiresCurrentIdentity(t *testing.T) {
	const valid = `{"type":"response.failed","response":{"id":"current","object":"response","status":"failed","usage":{"input_tokens":2,"output_tokens":3,"total_tokens":5},"error":{"code":"server_error","message":"private-failure"}}}`
	for name, wire := range map[string]string{
		"foreign":      strings.Replace(valid, "current", "foreign", 1),
		"early":        valid,
		"wrong status": strings.Replace(valid, `"status":"failed"`, `"status":"completed"`, 1),
		"wrong object": strings.Replace(valid, `"object":"response"`, `"object":"message"`, 1),
	} {
		s := responsesStreamState{provider: "fixture", selectedModel: "m"}
		if name != "early" {
			if _, _, err := s.consume([]byte(`{"type":"response.created","response":{"id":"current","object":"response","status":"in_progress","model":"m"}}`)); err != nil {
				t.Fatal(err)
			}
		}
		if c, done, err := s.consume([]byte(wire)); err == nil || done || c != nil || strings.Contains(err.Error(), "private-failure") {
			t.Errorf("%s: attributed unrelated upstream failure", name)
		}
	}
}
