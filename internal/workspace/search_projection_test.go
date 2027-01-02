package workspace

import (
	"strings"
	"testing"
)

func TestProjectedSearchLineBoundaries(t *testing.T) {
	const query = "needle"
	many := strings.Repeat("a\n", MaxExplorerReadBytes/2-8)
	for _, tt := range []struct {
		name    string
		content string
		line    int
		snippet string
	}{
		{"first of many", " NeEdLe \r\n" + many, 1, "NeEdLe"},
		{"last without LF", many + "\tNEEDLE\t", MaxExplorerReadBytes/2 - 7, "NEEDLE"},
		{"preserve blank lines", "\n\r\n \t\n\u3000NEEDLE α\r\nneedle", 4, "NEEDLE α"},
		{"no cross-line match", "nee\ndle\r\n", 0, ""},
		{"no match", many, 0, ""},
		{"empty", "", 0, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			line, snippet, ok := searchProjectedContent(tt.content, query)
			if line != tt.line || snippet != tt.snippet || ok != (tt.line > 0) {
				t.Fatalf("got line %d, snippet %q, matched %t", line, snippet, ok)
			}
		})
	}
}

func TestProjectedSearchMatchesWhenLowercaseExpands(t *testing.T) {
	line, snippet, ok := searchProjectedContent("\nȺ\nȺA\nⱥa", "ⱥa")
	if !ok || line != 3 || snippet != "ȺA" {
		t.Fatalf("got line %d, snippet %q, matched %t", line, snippet, ok)
	}
}

func BenchmarkProjectedSearch(b *testing.B) {
	many := strings.Repeat("a\n", MaxExplorerReadBytes/2-8)
	code := strings.Repeat("let itemValue = defaultValue;\n", MaxExplorerReadBytes/30-1)
	for _, tt := range []struct {
		name    string
		content string
		match   bool
	}{
		{"first", "needle\n" + many, true},
		{"last", many + "needle", true},
		{"miss", many, false},
		{"mixedCase", code + "Needle", true},
		{"oneLine", "Needle in a small document", true},
	} {
		b.Run(tt.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if _, _, got := searchProjectedContent(tt.content, "needle"); got != tt.match {
					b.Fatal("unexpected match")
				}
			}
		})
	}
}
