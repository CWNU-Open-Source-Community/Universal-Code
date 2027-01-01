package threadtranscript

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runactivity"
)

func TestQueuedOperatorDetailKeepsItsOwnDisplayRules(t *testing.T) {
	body := strings.Repeat("文", runactivity.MaxDetailRunes-2)
	for _, tc := range []struct{ name, input, want string }{
		{"original line endings", "A\r\nB", "A\r\nB"},
		{"uncut bytes", " \x01\xff\t", "\x01\xff"},
		{"exact fit", "\u3000" + body + "😀a\t", body + "😀a"},
		{"truncated", body + "😀ab", body + "😀…"},
		{"truncated invalid byte", "\xff" + body + "ab", "�" + body + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := projectOperatorMessage(Source{Event: &events.Event{}, OperatorStatus: "pending", OperatorContent: tc.input})
			if got.Detail != tc.want || got.Stage != StageStarted || !got.InstructionAuthorized {
				t.Fatalf("operator projection differs, bytes got %d want %d, stage=%s", len(got.Detail), len(tc.want), got.Stage)
			}
		})
	}
}

func BenchmarkQueuedOperatorDetail(b *testing.B) {
	source := Source{Event: &events.Event{}, OperatorContent: strings.Repeat("a", 1<<20), OperatorStatus: "pending"}
	b.ReportAllocs()
	for b.Loop() {
		if !strings.HasSuffix(projectOperatorMessage(source).Detail, "…") {
			b.Fatal("missing truncation marker")
		}
	}
}
