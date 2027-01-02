package threadtranscript

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestBuildKeepsSourceOrderAndTaskCopies(t *testing.T) {
	now := time.Now().UTC()
	page := func() []Source {
		records := []Source{
			eventSource("run-1", 1, 12, "thread.peer_message.sent", "{}", now),
			eventSource("run-1", 1, 13, "thread.peer_message.received", "{}", now),
			eventSource("run-2", 2, 12, "thread.peer_message.sent", "{}", now),
			eventSource("run-1", 3, 12, events.SupervisorToolBatchEvent,
				`{"tools":["read_file","read_file"],"stream_item_ids":["one","two"],"stream_call_ids":["first","second"]}`, now),
		}
		records[0].Task = &Task{ID: "earlier"}
		records[2].Task = &Task{ID: "other-run"}
		records[3].Task = &Task{ID: "later"}
		return records
	}
	for _, reversed := range []bool{false, true} {
		source, before := page(), page()
		if reversed {
			slices.Reverse(source)
			slices.Reverse(before)
		}
		items, err := Build("thread", source)
		if err != nil || len(items) != 5 {
			t.Fatalf("reversed=%t: got %d items, err=%v", reversed, len(items), err)
		}
		// The last task in transcript order wins for the same Run and sequence.
		for i, want := range []string{"later", "", "other-run", "later", "later"} {
			got := items[i].Task
			if (want == "" && got != nil) || (want != "" && (got == nil || got.ID != want)) {
				t.Fatalf("reversed=%t item %d: task=%+v, want %q", reversed, i, got, want)
			}
		}
		items[3].Task.ID = "changed"
		if items[3].CanonicalID != "one" || items[4].CanonicalID != "two" ||
			items[0].Task.ID != "later" || items[4].Task.ID != "later" || !reflect.DeepEqual(source, before) {
			t.Fatalf("reversed=%t: changed source order, tool order or a shared task", reversed)
		}
	}
}

func TestBuildRejectsDuplicateSourceOrderWithoutMutatingInput(t *testing.T) {
	now := time.Now().UTC()
	first := eventSource("run", 1, 1, "thread.peer_message.sent", "{}", now)
	last := eventSource("run", 1, 2, "thread.peer_message.received", "{}", now)
	for _, source := range [][]Source{{first, first, last}, {last, first, first}} {
		before := slices.Clone(source)
		if items, err := Build("thread", source); err == nil || items != nil || !slices.Equal(source, before) {
			t.Fatalf("duplicate source order: items=%v, err=%v, input changed=%t", items, err, !slices.Equal(source, before))
		}
	}
}

func BenchmarkBuildTranscriptPage(b *testing.B) {
	for _, tc := range []struct {
		name      string
		size      int
		taskEvery int
	}{
		{"single", 1, 0},
		{"ordered", 100, 0},
		{"reversed", 100, 0},
		{"sparse-tasks", 100, 10},
		{"all-tasks", 100, 1},
		{"activity", 100, 0},
	} {
		b.Run(tc.name, func(b *testing.B) {
			now := time.Now().UTC()
			page := make([]Source, tc.size)
			for i := range page {
				runID := fmt.Sprintf("run-20261114100000-%012d", i/25)
				kind := "thread.peer_message.received"
				if tc.name == "activity" {
					kind = events.AgentTurnStartedEvent
				}
				page[i] = eventSource(runID, int64(i/25+1), int64(5000+i%25), kind, "{}", now)
				page[i].Event.EventID = fmt.Sprintf("event-%d", i)
				if tc.taskEvery > 0 && i%tc.taskEvery == 0 {
					page[i].Task = &Task{ID: fmt.Sprintf("task-%d", i)}
				}
			}
			if tc.name == "reversed" {
				slices.Reverse(page)
			}
			b.ReportAllocs()
			for b.Loop() {
				items, err := Build("thread", page)
				if err != nil || len(items) != len(page) {
					b.Fatalf("got %d items, err=%v", len(items), err)
				}
			}
		})
	}
}
