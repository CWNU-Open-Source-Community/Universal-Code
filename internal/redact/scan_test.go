package redact

import (
	"regexp/syntax"
	"slices"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"
)

// Prove the fast rejection condition on the compiled rule's source. A new
// expression that cannot be proved here must omit the hint or extend the test.
func TestRequiredSubstringsInEveryMatch(t *testing.T) {
	for _, r := range defaultRules {
		if len(r.requiredAny) == 0 {
			continue
		}
		for _, hint := range r.requiredAny {
			// A regexp also sees malformed UTF-8 as RuneError, whereas
			// strings.Contains compares the original bytes.
			if hint == "" || strings.ContainsRune(hint, utf8.RuneError) {
				t.Fatalf("%s: expected a non-empty literal without RuneError", r.label)
			}
		}
		pattern, err := syntax.Parse(r.pattern.String(), syntax.Perl)
		if err != nil {
			t.Fatal(err)
		}
		var required func(*syntax.Regexp) bool
		required = func(expr *syntax.Regexp) bool {
			switch expr.Op {
			case syntax.OpLiteral:
				// A folded letter may be written in any member of its Unicode
				// fold cycle. For these literals accept only single-rune hints.
				hasCase := func(ch rune) bool { return unicode.SimpleFold(ch) != ch }
				if expr.Flags&syntax.FoldCase != 0 && slices.ContainsFunc(expr.Rune, hasCase) {
					for _, ch := range expr.Rune {
						if coveredFold(ch, r.requiredAny) {
							return true
						}
					}
					return false
				}
				literal := string(expr.Rune)
				return slices.ContainsFunc(r.requiredAny, func(hint string) bool {
					return strings.Contains(literal, hint)
				})
			case syntax.OpCharClass:
				// Only singleton ranges, as in the two assignment separators.
				for i := 0; i < len(expr.Rune); i += 2 {
					if expr.Rune[i] != expr.Rune[i+1] || !slices.Contains(r.requiredAny, string(expr.Rune[i])) {
						return false
					}
				}
				return len(expr.Rune) > 0
			case syntax.OpConcat:
				return slices.ContainsFunc(expr.Sub, required)
			case syntax.OpAlternate:
				for _, part := range expr.Sub {
					if !required(part) {
						return false
					}
				}
				return true
			case syntax.OpCapture:
				return required(expr.Sub[0])
			}
			return false
		}
		if !required(pattern) {
			t.Errorf("%s: cannot prove required substrings for every match", r.label)
		}
	}
}

func coveredFold(ch rune, hints []string) bool {
	for c := ch; ; {
		if !slices.Contains(hints, string(c)) {
			return false
		}
		c = unicode.SimpleFold(c)
		if c == ch {
			return true
		}
	}
}

func BenchmarkPlainTextProjection(b *testing.B) {
	for _, tc := range []struct {
		name  string
		value string
	}{
		{"short", "Review the current changes."},
		{"code", strings.Repeat("func example(user_id int) int { n := add(user_id, 1); return n - cost.Average() }\n", 750)},
		{"large", strings.Repeat("line 0001 "+strings.Repeat("sample ", 60)+"\n", 5000)},
		{"mixed", strings.Repeat("第 1 行，文档内容与多语言文本。\r\n", 18000)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.value)))
			for b.Loop() {
				if result := Text(tc.value); result.Text != tc.value || len(result.Findings) > 0 {
					b.Fatal("unexpected projection")
				}
			}
		})
	}
}
