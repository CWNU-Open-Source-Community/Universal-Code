package threadtranscript

import (
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runactivity"
)

func TestModelSeedConsumerMatchesProjection(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	cases := []struct {
		name, eventType, payload string
		bound, want              bool
	}{
		{"user", events.SessionMessageEvent, `{"role":"user","source_kind":"operator_message","content":"visible user"}`, false, false},
		{"assistant", events.SessionMessageEvent, `{"role":"assistant","source_kind":"model_response","content":"visible assistant"}`, false, true},
		{"bound assistant", events.SessionMessageEvent, `{"role":"assistant","source_kind":"model_response","content":"bound message"}`, true, false},
		{"nonpublic assistant", events.SessionMessageEvent, `{"role":"assistant","source_kind":"tool_result","content":"nonpublic assistant"}`, false, false},
		{"empty assistant", events.SessionMessageEvent, `{"role":"assistant","source_kind":"model_response","content":" "}`, false, false},
		{"malformed session message", events.SessionMessageEvent, "not json", false, false},
		{"tool", events.SessionMessageEvent, `{"role":"tool","source_kind":"tool_result","content":"tool output"}`, false, false},
		{"commentary", events.ModelPublicCommentaryEvent, `{"text":"visible commentary"}`, false, true},
		{"nonconsumer", events.ModelCompletedEvent, `{"provider":"test","model":"other"}`, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			source := eventSource("run-1", 1, 3, tc.eventType, tc.payload, now)
			source.OperatorMessageBound = tc.bound
			source.PageModelStart = &runactivity.ModelCallIdentity{AttemptID: "historical", ModelAttempt: 23, Model: "test / historical"}
			needs, err := ConsumesModelStart(source)
			if err != nil || needs != tc.want {
				t.Fatalf("consume=%t wanted %t, err=%v", needs, tc.want, err)
			}
			items, err := Build("thread-1", []Source{source})
			if err != nil {
				t.Fatal(err)
			}
			projected := false
			for _, item := range items {
				if item.AttemptID == "historical" && item.ModelAttempt == 23 && item.Model == "test / historical" {
					projected = true
				}
			}
			if projected != needs {
				t.Fatalf("historical attribution=%t != consumes=%t (items=%+v)", projected, needs, items)
			}
		})
	}
}
