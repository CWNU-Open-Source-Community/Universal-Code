package runactivity

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

func TestPublicActivityDetailBoundaries(t *testing.T) {
	prefix := strings.Repeat("界", MaxDetailRunes-1)
	for _, tc := range []struct{ name, input, want string }{
		{"whitespace", "\n\u3000\t", ""},
		{"short message in large buffer", strings.Repeat(" ", 5*MaxDetailRunes) + "ok\t", "ok"},
		{"line formatting", " A\tB\nC\x01D\u3000", "A\tB\nC�D"},
		{"exact fit", "\t" + prefix + "🌟\n", prefix + "🌟"},
		{"over by one", prefix + "🌟!", prefix + "…"},
		{"control before cutoff", "\x01" + prefix + "!", "�" + prefix[len("界"):] + "…"},
		{"invalid byte beyond cutoff", prefix + "🌟!\xff", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := cleanDetail(tc.input); got != tc.want {
				t.Fatalf("detail differs, bytes got %d want %d", len(got), len(tc.want))
			}
		})
	}
}

func BenchmarkPublicActivityMessage(b *testing.B) {
	for _, tc := range []struct{ name, content string }{
		{"small", "Review the current changes."},
		{"exact", strings.Repeat("行", MaxDetailRunes)},
		{"ascii_1MiB", strings.Repeat("a", 1<<20)},
		{"mixed_1MiB", strings.Repeat("🔵行\n", 1<<17)},
		{"controls_1MiB", strings.Repeat("A\x01B\n", 1<<18)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			content, err := json.Marshal(tc.content)
			if err != nil {
				b.Fatal(err)
			}
			payload := `{"role":"assistant","content":` + string(content) + `,"source_kind":"model_response"}`
			source := []events.Event{event(1, events.SessionMessageEvent, payload, time.Unix(10, 0).UTC())}
			b.ReportAllocs()
			for b.Loop() {
				got, err := Build("run-1", source, false)
				if err != nil || len(got.Items) != 1 || got.Items[0].Detail == "" {
					b.Fatalf("missing message, err=%v", err)
				}
			}
		})
	}
}
