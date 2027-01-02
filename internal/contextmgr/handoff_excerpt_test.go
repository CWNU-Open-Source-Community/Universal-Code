package contextmgr

import (
	"math"
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// Keep the original whole-rune definition as an independent reference for
// prose. Uncut input preserves its bytes, even when they are not valid UTF-8.
func referenceProseExcerpt(text string, limit int) string {
	if limit <= 0 {
		return ""
	}
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	if limit <= 3 {
		return string(runes[:limit])
	}
	marker := handoffExcerptMarker
	if limit < 96 {
		marker = shortHandoffExcerptMarker
	}
	if limit <= utf8.RuneCountInString(marker)+2 {
		marker = "..."
	}
	room := limit - utf8.RuneCountInString(marker)
	return string(runes[:(room+1)/2]) + marker + string(runes[len(runes)-room/2:])
}

func TestHandoffProseExcerptMatchesWholeRunes(t *testing.T) {
	check := func(text string) {
		t.Helper()
		n := utf8.RuneCountInString(strings.TrimSpace(text))
		for _, limit := range []int{-1, 0, 1, 2, 3, 4, 5, 6,
			len(shortHandoffExcerptMarker) + 2, len(shortHandoffExcerptMarker) + 3,
			95, 96, 97, MaxHandoffRecordChars, n - 1, n, n + 1, math.MaxInt} {
			got := excerptHandoffContent(text, limit)
			if want := referenceProseExcerpt(text, limit); got != want {
				t.Fatalf("limit %d, input %q: got %q, want %q", limit, text, got, want)
			}
		}
	}
	for _, text := range []string{
		"", " \n\u3000\t", " a ", "📍中e\u0301🙂", "[progress] a message, not JSON",
		strings.Repeat("😀", MaxHandoffRecordChars),
		"\u3000" + strings.Repeat("记录\r\n📝 abc", 256) + "\u00a0",
		"\xff\x80\x80" + strings.Repeat("m", 256) + "\xc0\xe2\x82",
	} {
		check(text)
	}
	rng := rand.New(rand.NewSource(73))
	pieces := []string{"A", "中", "🙂", "α", "\n", " ", "\u0301", "\u200d", "\xc2", "\x80", "\xff"}
	for range 128 {
		var s strings.Builder
		for range rng.Intn(512) {
			s.WriteString(pieces[rng.Intn(len(pieces))])
		}
		check(s.String())
	}
}

func TestHandoffExcerptTruncatedJSONIsLabeled(t *testing.T) {
	for _, text := range []string{
		`{"text":"` + strings.Repeat("行", 128) + `"}`,
		`["` + strings.Repeat("🙂", 128) + `"]`,
	} {
		if got := excerptHandoffContent(text, utf8.RuneCountInString(text)); got != text {
			t.Fatalf("complete JSON changed: %q", got)
		}
		if got, want := excerptHandoffContent(text, 96), referenceProseExcerpt("JSON excerpt:\n"+text, 96); got != want {
			t.Fatalf("JSON excerpt: got %q, want %q", got, want)
		}
	}
}

func BenchmarkWithOperatorExcerptSource(b *testing.B) {
	for _, tc := range []struct{ name, text string }{
		{"short", "Continue reviewing the README."},
		{"fits", strings.Repeat("行", MaxHandoffRecordChars)},
		{"just_over", strings.Repeat("行", MaxHandoffRecordChars+1)},
		{"ascii_1MiB", strings.Repeat("a", 1<<20)},
		{"mixed_1MiB", strings.Repeat("🔵行\n", 1<<17)},
	} {
		b.Run(tc.name, func(b *testing.B) {
			msg := Message{Content: tc.text}
			b.ReportAllocs()
			for b.Loop() {
				Section{}.WithOperatorExcerptSource(msg)
			}
		})
	}
}
