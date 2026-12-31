package workspaceidentity

import (
	"path"
	"strings"
	"testing"
)

// Deliberately independent rolling DP reference: ** either consumes no
// input or extends itself by one segment. This also checks aliasing parity
// outside validated production patterns (empty segments, malformed globs).
func referenceSegmentMatch(pattern, candidate string, exclude bool) bool {
	names := strings.Split(candidate, "/")
	row := make([]bool, len(names)+1)
	row[0] = true
	for _, part := range strings.Split(pattern, "/") {
		if part == "**" {
			for i := range names {
				row[i+1] = row[i+1] || row[i]
			}
			continue
		}
		for i := len(names) - 1; i >= 0; i-- {
			name := names[i]
			ok, _ := path.Match(part, name)
			if !ok && exclude && name == ProjectConfigDirectory {
				ok, _ = path.Match(part, PreviousProjectConfigDirectory)
			}
			row[i+1] = row[i] && ok
		}
		row[0] = false
	}
	return row[len(names)]
}

func TestPathMatchAgainstReference(t *testing.T) {
	words := func(alphabet []string, max int) []string {
		var result []string
		frontier := append([]string(nil), alphabet...)
		for depth := 1; depth <= max; depth++ {
			result = append(result, frontier...)
			if depth == max {
				break
			}
			var next []string
			for _, prefix := range frontier {
				for _, part := range alphabet {
					next = append(next, prefix+"/"+part)
				}
			}
			frontier = next
		}
		return result
	}
	patterns := words([]string{"a", "b", "**", "?", "[ab]", ".prayu", ""}, 3)
	candidates := words([]string{"a", "b", "雪", ".universal-code", ""}, 3)
	patterns = append(patterns, "**/a/**/b/**/a", "**/**/**/b/**", "***/a", "[", `\*`, "**/雪*/**")
	candidates = append(candidates, "a/a/b/b/a", "雪地/a", "*", "a/.universal-code/b/.universal-code")
	for _, p := range patterns {
		for _, c := range candidates {
			for _, exclude := range []bool{false, true} {
				if got, want := matchPath(p, c, exclude), referenceSegmentMatch(p, c, exclude); got != want {
					t.Fatalf("pattern=%q path=%q exclusion=%v: got %v, want %v", p, c, exclude, got, want)
				}
			}
		}
	}
}

func FuzzWorkspacePathMatch(f *testing.F) {
	for _, seed := range [][2]string{
		{"**/a/**/a/end", "a/a/a/a/end"}, {"a/**/**", "a"}, {"**/**/b/**", "b/b"},
		{".prayu", ".universal-code"}, {"**/[雪a]/**", "nested/雪"}, {"**//", "//"},
		{"**/[", "a/x"}, {"", ""},
	} {
		f.Add(seed[0], seed[1], true)
	}
	f.Fuzz(func(t *testing.T, p, c string, exclude bool) {
		if len(p) > 256 || len(c) > 256 {
			t.Skip()
		}
		if got, want := matchPath(p, c, exclude), referenceSegmentMatch(p, c, exclude); got != want {
			t.Fatalf("%q vs %q exclusion=%t: got %t want %t", p, c, exclude, got, want)
		}
	})
}
