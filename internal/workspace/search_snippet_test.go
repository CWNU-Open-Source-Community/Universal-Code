package workspace

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestSearchSnippetIncludesOriginalMatch(t *testing.T) {
	const mark = "…"
	pad := strings.Repeat("温度", 160)
	maxQuery := strings.Repeat("🌟", MaxSearchQueryRunes)
	for _, tc := range []struct {
		name, before, match, after, query string
		wantLeft, wantRight               bool
	}{
		{"both sides and width-changing case", strings.Repeat("İ,K,", 160) + "站点:", "KELVIN 温度", pad, "kelvin 温度", true, true},
		{"growing lowercase before and inside match", strings.Repeat("Ⱥ℃", 180), "Ⱥ报表", pad, "ⱥ报表", true, true},
		{"late Chinese with emoji", pad, "🌟测量", "", "🌟测量", true, false},
		{"match at start", "", "MATCH", pad, "match", false, true},
		{"full-width limit", pad, maxQuery, pad, maxQuery, false, false},
		{"ordinary short line", "prefix: ", "Kelvin", " OK", "kelvin", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l, snippet, found := searchProjectedContent("other\n  "+tc.before+tc.match+tc.after+"  \n", tc.query)
			if l != 2 || !found || !utf8.ValidString(snippet) || len(snippet) > MaxSearchSnippetBytes ||
				!strings.Contains(snippet, tc.match) || strings.HasPrefix(snippet, mark) != tc.wantLeft ||
				strings.HasSuffix(snippet, mark) != tc.wantRight {
				t.Fatalf("line=%d, found=%t, snippet=%q (%d bytes)", l, found, snippet, len(snippet))
			}
			body := strings.TrimSuffix(strings.TrimPrefix(snippet, mark), mark)
			if !strings.Contains(tc.before+tc.match+tc.after, body) {
				t.Fatalf("output is not a contiguous excerpt of the projected source: %q", body)
			}
			if len(tc.before+tc.match+tc.after) <= MaxSearchSnippetBytes && snippet != tc.before+tc.match+tc.after {
				t.Fatalf("short line changed: %q", snippet)
			}
		})
	}
}

func TestSearchSnippetRemainsProjectedAndPreservesFirstHit(t *testing.T) {
	root := t.TempDir()
	line := strings.Repeat("测量,", 120) + "API_KEY=synthetic-example-value 站点: KELVIN; late kelvin"
	if err := os.WriteFile(filepath.Join(root, "data.csv"), []byte("header\n"+line), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Search(root, "demo", "kelvin")
	if err != nil || len(s.Results) != 1 {
		t.Fatalf("got %v %v", s.Results, err)
	}
	r := s.Results[0]
	if r.Path != "data.csv" || r.Line != 2 || r.MatchKind != "content" ||
		!strings.Contains(r.Snippet, "站点: KELVIN") || strings.Contains(r.Snippet, "synthetic-example-value") ||
		r.Provenance.InstructionAuthorized || r.ContentTruncated || s.Truncated {
		t.Fatalf("incorrect projection: %+v", r)
	}
}
