package llm

import (
	"strings"
	"testing"
)

func TestItemStreamReservesTerminalSequence(t *testing.T) {
	fresh := func(t *testing.T) *ItemStreamAccumulator {
		t.Helper()
		a, err := NewItemStreamAccumulator("response", "provider", "model")
		if err != nil {
			t.Fatal(err)
		}
		if _, _, err = a.Consume(ChatChunk{Text: "a"}); err != nil {
			t.Fatal(err)
		}
		return a
	}
	for _, outcome := range []Outcome{OutcomeCancelled, OutcomeInvalidResponse} {
		a := fresh(t)
		a.sequence = MaxItemStreamEvents - 1
		if _, events, err := a.Consume(ChatChunk{Text: "b"}); err == nil || len(events) != 0 || a.Sequence() != MaxItemStreamEvents-1 || a.textBytes != 1 {
			t.Fatal("a non-terminal fragment consumed the last event or mutated the accepted prefix")
		}
		terminal := a.Abort(outcome)
		if len(terminal) != 1 || terminal[0].Sequence != MaxItemStreamEvents || terminal[0].Outcome != outcome || len(a.Abort(outcome)) != 0 {
			t.Fatal("abort did not produce one bounded terminal")
		}
	}
	for _, offset := range []int{1, 2} {
		a := fresh(t)
		a.sequence = MaxItemStreamEvents - offset
		_, events, err := a.Consume(ChatChunk{Done: true, Usage: &Usage{InputTokens: 1, OutputTokens: 1, TotalTokens: 2}})
		if offset == 2 {
			if err != nil || len(events) != 2 || events[1].Type != StreamResponseCompleted || events[1].Sequence != MaxItemStreamEvents {
				t.Fatalf("legal final sequence: %v", err)
			}
		} else if err == nil || len(events) != 0 || len(a.Abort(OutcomeInvalidResponse)) != 1 {
			t.Fatal("accepted multi-event terminal overflow")
		}
	}
}

func TestToolArgumentAppendRollback(t *testing.T) {
	a, err := NewItemStreamAccumulator("local", "provider", "model")
	if err != nil {
		t.Fatal(err)
	}
	src := newProviderStreamEvents("provider", "model", "wire", StreamGranularityDelta)
	item := StreamEvent{Type: StreamOutputItemStarted, ItemID: "tool", ItemType: StreamItemToolCall, ItemStatus: StreamItemInProgress}
	start := []StreamEvent{src.start(), src.emit(item)}
	item.CallID, item.ToolName, item.Type = "call", "workspace_change", StreamToolCallStarted
	start = append(start, src.emit(item))
	item.Type = StreamToolArgumentDelta
	const prefix = `{"path":"`
	for _, part := range []string{"{", `"path"`, `:"`} {
		item.ArgumentDelta = part
		start = append(start, src.emit(item))
	}
	if _, _, err := a.Consume(ChatChunk{Events: start}); err != nil {
		t.Fatal(err)
	}
	item.ArgumentDelta = "discarded"
	bad := src.emit(item)
	if _, _, err := a.Consume(ChatChunk{Events: []StreamEvent{bad, bad}}); err == nil {
		t.Fatal("duplicate sequence accepted")
	}
	if strings.Join(a.itemOrder[0].argumentParts, "") != prefix {
		t.Fatal("rejected fragment entered prefix")
	}
	bad.ArgumentDelta = `demo.html"}`
	if _, _, err := a.Consume(ChatChunk{Events: []StreamEvent{bad}}); err != nil {
		t.Fatal(err)
	}
	if strings.Join(a.itemOrder[0].argumentParts, "") != prefix+bad.ArgumentDelta {
		t.Fatal("rollback corrupted accepted input")
	}
}

func BenchmarkItemStreamToolFragments(b *testing.B) {
	src := newProviderStreamEvents("provider", "model", "wire", StreamGranularityDelta)
	item := StreamEvent{Type: StreamOutputItemStarted, ItemID: "tool", ItemType: StreamItemToolCall, ItemStatus: StreamItemInProgress}
	start := []StreamEvent{src.start(), src.emit(item)}
	item.CallID, item.ToolName, item.Type = "call", "workspace_change", StreamToolCallStarted
	start = append(start, src.emit(item))
	item.Type, item.ArgumentDelta = StreamToolArgumentDelta, strings.Repeat("x", 64)
	chunks := make([]ChatChunk, 1024)
	for i := range chunks {
		chunks[i] = ChatChunk{Events: []StreamEvent{src.emit(item)}}
	}
	b.ReportAllocs()
	b.ResetTimer()
	for range b.N {
		a, err := NewItemStreamAccumulator("local", "provider", "model")
		if err != nil {
			b.Fatal(err)
		}
		if _, _, err = a.Consume(ChatChunk{Events: start}); err != nil {
			b.Fatal(err)
		}
		for _, chunk := range chunks {
			if _, _, err = a.Consume(chunk); err != nil {
				b.Fatal(err)
			}
		}
	}
}
