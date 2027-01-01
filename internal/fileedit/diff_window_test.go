package fileedit

import (
	"strings"
	"testing"
)

func TestUnifiedDiffPhysicalLineWindows(t *testing.T) {
	const header = "--- a/notes.txt\n+++ b/notes.txt\n"
	const marker = "\\ No newline at end of file\n"
	for _, tc := range []struct {
		name, before, after, patch string
	}{
		{"delete-all", "one\n", "", "@@ -1,1 +0,0 @@\n-one\n"},
		{"repeated-insert", "x\nx\nx\nx\nx\ntail\n", "x\nx\nx\nx\nx\nx\ntail\n",
			"@@ -3,4 +3,5 @@\n x\n x\n x\n+x\n tail\n"},
		{"partial-suffix", "hit\nend\n", "newhit\nend\n",
			"@@ -1,2 +1,2 @@\n-hit\n+newhit\n end\n"},
		{"partial-prefix", "abc", "abcd",
			"@@ -1,1 +1,1 @@\n-abc\n" + marker + "+abcd\n" + marker},
		{"full-rewrite", "a\nsame\nend", "b\nsame\nlast",
			"@@ -1,3 +1,3 @@\n-a\n-same\n-end\n" + marker + "+b\n+same\n+last\n" + marker},
		{"unchanged", "a\nb\nc\nd", "a\nb\nc\nd",
			"@@ -2,3 +2,3 @@\n b\n c\n d\n" + marker},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := UnifiedDiff("notes.txt", tc.before, tc.after); got != header+tc.patch {
				t.Fatalf("got %q, want %q", got, header+tc.patch)
			}
		})
	}
}

func TestUnifiedDiffBlockBoundaries(t *testing.T) {
	const want = "--- a/notes.txt\n+++ b/notes.txt\n@@ -3,7 +3,7 @@\n" +
		" p1\n p2\n p3\n-旧\r\n+新\r\n q0\n q1\n q2\n"
	for _, n := range []int{4092, 4094, 4095, 4096, 4097, 8191} {
		prefix := strings.Repeat("a", n) + "界\r\np0\np1\np2\np3\n"
		suffix := "q0\nq1\nq2\nq3\n界" + strings.Repeat("b", n)
		if got := UnifiedDiff("notes.txt", prefix+"旧\r\n"+suffix, prefix+"新\r\n"+suffix); got != want {
			t.Fatalf("padding %d: got %.200q, want %q", n, got, want)
		}
	}
}

func BenchmarkUnifiedDiffWindows(b *testing.B) {
	const size = 256 << 10
	line := strings.Repeat("sample ", 11) + "ok\n"
	for _, tc := range []struct {
		name, pattern string
	}{
		{"ordinary", line}, {"short-lf", "x\n"}, {"short-crlf", "x\r\n"},
	} {
		side := strings.Repeat(tc.pattern, (size-16)/(2*len(tc.pattern)))
		benchmarkUnifiedDiff(b, tc.name, side+"old line\n"+side, side+"new line\n"+side)
	}
	benchmarkUnifiedDiff(b, "rewrite", strings.Repeat("old line\n", size/9), strings.Repeat("new line\n", size/9))
	benchmarkUnifiedDiff(b, "tiny", "a\nb\nc\n", "a\nx\nc\n")
}

func benchmarkUnifiedDiff(b *testing.B, name, before, after string) {
	b.Run(name, func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if UnifiedDiff("notes.txt", before, after) == "" {
				b.Fatal("empty diff")
			}
		}
	})
}
