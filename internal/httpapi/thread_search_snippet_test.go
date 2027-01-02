package httpapi

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestThreadSearchSnippet(t *testing.T) {
	lead := strings.Repeat("界", 45)
	long := strings.Repeat("界", 901)
	full := strings.Repeat("😀", 360)
	needle := strings.Repeat("a", domain.MaxThreadTitleQueryRunes-1) + "b"
	for _, tc := range []struct{ name, content, query, want string }{
		{"spaces", "\tA\r\n\u00a0b\u3000C\v", "a  b", "A b C"},
		{"blank", " \t\u2002\n", "q", ""},
		{"first match", long + "FirST\n word then FIRST word", "first\tword", "…" + lead + "FirST word then FIRST word"},
		{"fold only ASCII", "K" + long + "K", "k", "…" + lead + "K"},
		{"no leading mark", lead + "⭐", "⭐", lead + "⭐"},
		{"space at start", long + "\t \n" + lead[len("界"):] + "🎉", "🎉", "… " + lead[len("界"):] + "🎉"},
		{"overlapping prefixes", strings.Repeat("a", 960) + "B", needle, "…" + strings.Repeat("a", 300) + "B"},
		{"exact width", full + "\t ", "😀", full},
		{"trailing space at limit", full + " \n end", "😀", full + "…"},
		{"fallback without match", long, "absent", strings.Repeat("界", 360) + "…"},
		{"both markers", long + "Hit" + long, "hit", "…" + lead + "Hit" + strings.Repeat("界", 312) + "…"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := newThreadSnippetQuery(tc.query).snippet(tc.content); got != tc.want {
				t.Fatalf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func BenchmarkThreadSearchSnippet(b *testing.B) {
	for _, tc := range []struct{ name, content string }{
		{"short", "Where is the Test report?"},
		{"first", "Test" + strings.Repeat("a", (1<<20)-4)},
		{"last", strings.Repeat("A", (1<<20)-4) + "TeSt"},
		{"mixed", strings.Repeat("A BC中\n", (1<<17)-1) + "    TEST"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if newThreadSnippetQuery("test").snippet(tc.content) == "" {
					b.Fatal("empty search snippet")
				}
			}
		})
	}
}
