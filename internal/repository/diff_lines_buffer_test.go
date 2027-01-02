package repository

import (
	"context"
	"strings"
	"testing"
)

func TestLineEditsAtLineLimit(t *testing.T) {
	// Exercise both directions of the disjoint path with a final line
	// that has no newline. Its count is not captured by counting '\n'.
	repeated := strings.Repeat("same\r\n", MaxDiffLines-1)
	text := repeated + "last"
	for _, tc := range []struct {
		before, after string
		kind          byte
	}{{text, "", '-'}, {"", text, '+'}} {
		edits, ok := lineEdits(t.Context(), tc.before, tc.after)
		if !ok || len(edits) != MaxDiffLines {
			t.Fatalf("%c: got %d edits, complete=%t", tc.kind, len(edits), ok)
		}
		for i, edit := range edits {
			want := "same\r\n"
			if i == MaxDiffLines-1 {
				want = "last"
			}
			if edit != (diffLine{tc.kind, want}) {
				t.Fatalf("%c: unexpected edit at %d: %#v", tc.kind, i, edit)
			}
		}
	}
	if edits, ok := lineEdits(t.Context(), text+"\nextra", ""); ok || edits != nil {
		t.Fatal("accepted unterminated line beyond the limit")
	}
}

func TestLineEditsUnevenMiddle(t *testing.T) {
	// The middle has an odd distance, repeated matches and unchanged
	// context on both sides. Compare the exact ordering and bounded patch.
	body := strings.Repeat("a\r\nb\n", 12_000)
	before := "header\nold\n" + body + "old end\ntail"
	after := "header\nnew\nmore\n" + body + "new end\ntail"
	assertCompactLineTrace(t, before, after, 0)
	assertCompactLineTrace(t, after, before, 0)
	assertCompactLineTrace(t, before, after, 7) // Final cancellation check at distance 5.
}

func TestRenderLinePatchHunkOffsets(t *testing.T) {
	// Six unchanged lines join adjacent changes; seven split them. The
	// extra insertion in the first hunk shifts the second new-file offset.
	edits := []diffLine{{'+', "a\n"}, {'+', "b\n"}}
	for range 6 {
		edits = append(edits, diffLine{' ', "x\n"})
	}
	edits = append(edits, diffLine{'-', "c\n"})
	for range 7 {
		edits = append(edits, diffLine{' ', "y\r\n"})
	}
	edits = append(edits, diffLine{'+', "z"})
	want := "--- a/f\n+++ b/f\n@@ -1,10 +1,11 @@\n+a\n+b\n" +
		strings.Repeat(" x\n", 6) + "-c\n" + strings.Repeat(" y\r\n", 3) +
		"@@ -12,3 +13,4 @@\n" + strings.Repeat(" y\r\n", 3) +
		"+z\n\\ No newline at end of file\n"
	got, add, del, truncated := renderLinePatch("f", edits, len(want))
	if got != want || add != 3 || del != 1 || truncated {
		t.Fatalf("unexpected patch +%d/-%d truncated=%t: %q", add, del, truncated, got)
	}
}

func TestRenderLinePatchLongUTF8Line(t *testing.T) {
	text := strings.Repeat("猫", MaxDiffPatchBytes/3+1) + "\n"
	edits := []diffLine{{'-', text}, {'+', "new\n"}}
	full := "--- a/f\n+++ b/f\n@@ -1,1 +1,1 @@\n-" + text + "+new\n"
	for _, limit := range []int{0, 42, 43, 44, 87, 88, 89, MaxDiffPatchBytes, len(full) - 1, len(full)} {
		want, limited := boundPatch(full, limit)
		got, add, del, truncated := renderLinePatch("f", edits, limit)
		if got != want || add != 1 || del != 1 || truncated != limited {
			t.Fatalf("limit %d: got %d bytes +%d/-%d truncated=%t", limit, len(got), add, del, truncated)
		}
	}
}

func preCanceledLineEditCases() []struct{ name, before, after string } {
	// 99,999 lines under the current bound; only the last (unterminated)
	// line can differ. Build the strings outside measured calls.
	prefix := strings.Repeat("same\r\n", MaxDiffLines-2)
	before := prefix + "old"
	return []struct{ name, before, after string }{
		{"identical", before, before},
		{"last-line-change", before, prefix + "new"},
	}
}

func TestPreCanceledLineEditsSkipBuffers(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range preCanceledLineEditCases() {
		t.Run(tc.name, func(t *testing.T) {
			allocs := testing.AllocsPerRun(3, func() {
				if edits, ok := lineEdits(ctx, tc.before, tc.after); edits != nil || ok {
					t.Fatalf("pre-canceled diff returned %d edits, complete=%t", len(edits), ok)
				}
			})
			if allocs != 0 {
				t.Fatalf("pre-canceled diff allocated %g times; want no buffers", allocs)
			}
		})
	}
}

func BenchmarkPreCanceledLineEdits(b *testing.B) {
	ctx, cancel := context.WithCancel(b.Context())
	cancel()
	for _, tc := range preCanceledLineEditCases() {
		b.Run(tc.name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				if edits, ok := lineEdits(ctx, tc.before, tc.after); edits != nil || ok {
					b.Fatal("pre-canceled diff produced a result")
				}
			}
		})
	}
}
