package contextmgr

import (
	"math/rand"
	"strings"
	"testing"
	"unicode/utf8"
)

// referenceTextEstimate expresses the budget definition independently of the
// production scan. Fields never spans a non-ASCII rune; invalid UTF-8 uses
// the width returned by DecodeRuneInString, matching the pre-optimization rule.
func referenceTextEstimate(value string) int {
	total := 0
	for len(value) > 0 {
		end := strings.IndexFunc(value, func(r rune) bool { return r >= utf8.RuneSelf })
		if end < 0 {
			end = len(value)
		}
		if end > 0 {
			total += max(len(strings.Fields(value[:end])), (end+3)/4)
			value = value[end:]
		} else {
			_, width := utf8.DecodeRuneInString(value)
			total += width
			value = value[width:]
		}
	}
	return total
}

func TestEstimateTokensMatchesReference(t *testing.T) {
	check := func(s string) {
		t.Helper()
		if got, want := EstimateTokens(s), referenceTextEstimate(s); got != want {
			t.Fatalf("EstimateTokens(%q) = %d, want %d", s, got, want)
		}
	}
	for _, s := range []string{"", "a b c d e", " \t\n\v\f\r", "\x00\x1c\x7f",
		"12345世e\u00a0f😊a b", "\xc3\x28\xe2\x82", strings.Repeat("b ", 32768)} {
		check(s)
	}
	// Exhaust all adjacent byte pairs, including invalid UTF-8 and control
	// bytes. A surrounding word distinguishes a separator from an interstitial.
	for a := 0; a < 256; a++ {
		for b := 0; b < 256; b++ {
			check(string([]byte{'x', byte(a), byte(b), 'y'}))
		}
	}
	rng := rand.New(rand.NewSource(73))
	for i := 0; i < 1000; i++ {
		p := make([]byte, rng.Intn(256))
		for j := range p {
			p[j] = byte(rng.Intn(256))
		}
		check(string(p))
	}
}

func BenchmarkEstimateTokenInputs(b *testing.B) {
	cases := []struct{ name, value string }{
		{"empty", ""},
		{"role", "assistant"},
		{"ascii_report", strings.Repeat("File main.go: check the returned error before continuing.\n", 256)},
		{"mixed_report", strings.Repeat("行 17：修改 main.go，已保留 note 记录。\n", 256)},
		{"all_cjk", strings.Repeat("保留主线历史", 1024)},
		{"compact_json", strings.Repeat(`{"line":17,"content":"update","ok":true}`, 256)},
	}
	for _, tc := range cases {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			b.SetBytes(int64(len(tc.value)))
			for b.Loop() {
				EstimateTokens(tc.value)
			}
		})
	}
}
