package runactivity

import (
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestActivityFieldsAreIsolatedPerEvent(t *testing.T) {
	const completed = `{"model":"old","provider":"local","model":"new","attempt_id":"run-a","model_attempt":2,"tool_round":3,"elapsed_millis":87,"usage":{"total_tokens":300}}`
	const partial = `{"model":"other","provider":5,"elapsed_millis":"123","usage":{"total_tokens":11}}`
	const broken = `{"model":"missing","attempt_id":"unfinished",`
	now := time.Unix(1000, 0).UTC()
	out, err := Build("run-1", []events.Event{
		event(3, events.ModelStartedEvent, broken, now),
		event(1, events.ModelCompletedEvent, completed, now),
		event(2, events.ModelCompletedEvent, partial, now),
	}, false)
	if err != nil || len(out.Items) != 3 {
		t.Fatalf("project model events: %d items, err=%v", len(out.Items), err)
	}
	first, next, last := out.Items[0], out.Items[1], out.Items[2]
	if first.Detail != "local / new · 300 tokens · 87 ms" || first.ModelName != "new" ||
		first.AttemptID != "run-a" || first.ModelAttempt != 2 || first.ToolRound != 3 {
		t.Fatalf("completed event lost a field: %+v", first)
	}
	if next.Detail != "other · 11 tokens" || next.Model != "other" || next.AttemptID != "" ||
		next.ModelAttempt != 0 || next.ToolRound != 0 {
		t.Fatalf("invalid fields affected other values or reused a previous event: %+v", next)
	}
	if last.Model != "" || last.AttemptID != "" || last.Detail != "" {
		t.Fatalf("malformed object supplied partial model metadata: %+v", last)
	}
	if got := ProjectModelCallIdentity(completed); got.Model != first.Model || got.ModelName != first.ModelName ||
		got.AttemptID != first.AttemptID || got.ModelAttempt != first.ModelAttempt {
		t.Fatalf("independent identity disagrees with event: %+v", got)
	}
}

func BenchmarkActivityPayload(b *testing.B) {
	const prefix = `{"model":"demo","provider":"local","attempt_id":"run-a","model_attempt":1,"tool_round":1,"elapsed_millis":123,"usage":{"total_tokens":45},"other":"`
	const detail = "local / demo · 45 tokens · 123 ms"
	large := prefix + strings.Repeat("x", 32768) + `"}`
	for _, tc := range []struct{ name, kind, payload, detail string }{
		{"small", events.ModelCompletedEvent, prefix + `"}`, detail},
		{"large", events.ModelCompletedEvent, large, detail},
		{"no_fields", events.AgentTurnCompletedEvent, large, ""},
	} {
		b.Run(tc.name, func(b *testing.B) {
			source := []events.Event{event(1, tc.kind, tc.payload, time.Time{})}
			b.ReportAllocs()
			for b.Loop() {
				out, err := Build("run-1", source, false)
				if err != nil || len(out.Items) != 1 || out.Items[0].Detail != tc.detail {
					b.Fatal("unexpected activity")
				}
			}
		})
	}
}
