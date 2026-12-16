package application

import (
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestToolProgressOnlyPublishesNamesFromTheCurrentRequest(t *testing.T) {
	for _, tc := range []struct {
		name, label string
		started     bool
	}{
		{"workspace_change", "workspace_change", true},
		{"workspace_read", "redacted_tool", false},
		{"arbitrary_private_marker", "redacted_tool", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := modelStreamAggregator{offeredTools: map[string]struct{}{"workspace_change": {}}}
			events := []llm.StreamEvent{
				{Sequence: 1, Type: llm.StreamToolCallStarted, ToolName: tc.name},
				{Sequence: 2, Type: llm.StreamToolCallCompleted, ToolName: tc.name},
			}
			if err := a.acceptStreamEvents(events); err != nil {
				t.Fatal(err)
			}
			if len(a.pendingBoundaries) != 2 || a.fileCallStarted != tc.started {
				t.Fatalf("progress: %+v", a.pendingBoundaries)
			}
			for n, boundary := range a.pendingBoundaries {
				if boundary.ToolName != tc.label || events[n].ToolName != tc.name {
					t.Fatal("progress leaked a name or replaced the received call")
				}
			}
		})
	}
}
