package repository

import (
	"context"
	"fmt"
	"math/rand/v2"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// The frozen full-width history from 26d6dd53246ab3bba2a93e7d0be59d43337366bf
// is the oracle for exact edit ordering (not just minimal edit distance).
// Keep the original common-line check independent of the fast paths.
func fullWidthTraceLineEdits(ctx context.Context, before, after string) ([]diffLine, bool) {
	if strings.Count(before, "\n") > MaxDiffLines || strings.Count(after, "\n") > MaxDiffLines {
		return nil, false
	}
	a, b := diffLines(before), diffLines(after)
	if len(a) > MaxDiffLines || len(b) > MaxDiffLines {
		return nil, false
	}
	prefix, suffix := 0, 0
	for prefix < len(a) && prefix < len(b) && a[prefix] == b[prefix] {
		prefix++
	}
	for suffix < len(a)-prefix && suffix < len(b)-prefix && a[len(a)-1-suffix] == b[len(b)-1-suffix] {
		suffix++
	}
	x, y := a[prefix:len(a)-suffix], b[prefix:len(b)-suffix]
	var middle []diffLine
	if !fullWidthTraceHasCommonLine(x, y) {
		for _, line := range x {
			middle = append(middle, diffLine{'-', line})
		}
		for _, line := range y {
			middle = append(middle, diffLine{'+', line})
		}
	} else {
		var ok bool
		middle, ok = fullWidthTraceMyers(ctx, x, y)
		if !ok {
			return nil, false
		}
	}
	if ctx.Err() != nil {
		return nil, false
	}
	result := make([]diffLine, 0, prefix+len(middle)+suffix)
	for _, line := range a[:prefix] {
		result = append(result, diffLine{' ', line})
	}
	result = append(result, middle...)
	for _, line := range a[len(a)-suffix:] {
		result = append(result, diffLine{' ', line})
	}
	return result, true
}

func fullWidthTraceHasCommonLine(a, b []string) bool {
	seen := make(map[string]struct{}, len(a))
	for _, line := range a {
		seen[line] = struct{}{}
	}
	for _, line := range b {
		if _, ok := seen[line]; ok {
			return true
		}
	}
	return false
}

func fullWidthTraceMyers(ctx context.Context, a, b []string) ([]diffLine, bool) {
	limit := min(len(a)+len(b), maxDiffDistance)
	offset := limit + 1
	v := make([]int, 2*limit+3)
	trace := make([][]int, 0, limit+1)
	work := 0
	for d := 0; d <= limit; d++ {
		if ctx.Err() != nil {
			return nil, false
		}
		for k := -d; k <= d; k += 2 {
			i := offset + k
			x := v[i-1] + 1
			if k == -d || (k != d && v[i-1] < v[i+1]) {
				x = v[i+1]
			}
			y := x - k
			work++
			for x < len(a) && y < len(b) && a[x] == b[y] {
				x++
				y++
				work++
			}
			if work > maxDiffWork {
				return nil, false
			}
			v[i] = x
			if x >= len(a) && y >= len(b) {
				var edits []diffLine
				for depth := d; depth > 0; depth-- {
					previous := trace[depth-1]
					k := x - y
					pk := k - 1
					if k == -depth || (k != depth && previous[offset+k-1] < previous[offset+k+1]) {
						pk = k + 1
					}
					px := previous[offset+pk]
					py := px - pk
					for x > px && y > py {
						x--
						y--
						edits = append(edits, diffLine{' ', a[x]})
					}
					if x == px {
						y--
						edits = append(edits, diffLine{'+', b[y]})
					} else {
						x--
						edits = append(edits, diffLine{'-', a[x]})
					}
				}
				for x > 0 && y > 0 {
					x--
					y--
					edits = append(edits, diffLine{' ', a[x]})
				}
				slices.Reverse(edits)
				return edits, true
			}
		}
		trace = append(trace, slices.Clone(v))
	}
	return nil, false
}

type traceCheckContext struct {
	context.Context
	calls    int
	cancelAt int
}

func (c *traceCheckContext) Err() error {
	c.calls++
	if c.cancelAt > 0 && c.calls >= c.cancelAt {
		return context.Canceled
	}
	return nil
}

func assertCompactLineTrace(t *testing.T, before, after string, cancelAt int) {
	t.Helper()
	reference := &traceCheckContext{Context: context.Background(), cancelAt: cancelAt}
	candidate := &traceCheckContext{Context: context.Background(), cancelAt: cancelAt}
	// The candidate probes Err once at entry. Keep cancelAt mapped to the
	// same Myers or final poll in the frozen oracle and the candidate.
	if cancelAt > 0 {
		candidate.cancelAt++
	}
	want, wantOK := fullWidthTraceLineEdits(reference, before, after)
	got, gotOK := lineEdits(candidate, before, after)
	if gotOK != wantOK || !reflect.DeepEqual(got, want) || reference.calls+1 != candidate.calls {
		t.Fatalf("trace mismatch before/after bytes %d/%d cancelAt %d complete got/want=%t/%t cancellation checks got/want=%d/%d", len(before), len(after), cancelAt, gotOK, wantOK, candidate.calls, reference.calls+1)
	}
	if gotOK {
		for _, limit := range []int{71, MaxDiffPatchBytes} {
			p1, a1, d1, t1 := renderLinePatch("plain.txt", want, limit)
			p2, a2, d2, t2 := renderLinePatch("plain.txt", got, limit)
			if p1 != p2 || a1 != a2 || d1 != d2 || t1 != t2 {
				t.Fatal("rendered patch projection changed")
			}
		}
	}
}

func tracePreviewFixture(key string) (string, string) {
	if key == "tiny" {
		return "the cat\nwas here\nlast night\n", "the cat\nis here\nlast night\n"
	}
	n, changes := 5000, 2
	switch key {
	case "sparse32":
		changes = 32
	case "spanning200":
		changes = 200
	case "dense500":
		changes = 500
	case "distanceReject":
		n = 2000
	case "cap1024":
		n = 514
	case "cap1025":
		n = 515
	}
	a, b := make([]string, n), make([]string, n)
	for i := range a {
		a[i] = fmt.Sprintf("plain line %05d sample text\n", i)
		b[i] = a[i]
	}
	switch key {
	case "cap1024", "cap1025":
		for i := range b {
			if i != 1 && i != 2 {
				b[i] = fmt.Sprintf("replacement %d\n", i)
			}
		}
		if key == "cap1025" {
			b = b[:len(b)-1]
		}
	case "distanceReject":
		for i := range b {
			b[i] = a[n-1-i]
		}
	case "disjoint":
		for i := range b {
			b[i] = "not a matching line\n"
		}
	case "identical":
	default:
		for j := 0; j < changes; j++ {
			i := j * (n - 1) / (changes - 1)
			b[i] = fmt.Sprintf("replacement line %d\n", i)
		}
	}
	return strings.Join(a, ""), strings.Join(b, "")
}

func TestCompactLineTraceEquivalence(t *testing.T) {
	// Exhaust all sequences of 0 through 4 terminated lines over three
	// symbols. Check terminal newline presence independently for each side.
	initial := []string{""}
	for d, front := 0, initial; d < 4; d++ {
		var next []string
		for _, p := range front {
			for _, s := range []string{"A\n", "b\r\n", "字😀\n"} {
				next = append(next, p+s)
			}
		}
		initial = append(initial, next...)
		front = next
	}
	for i, before := range initial {
		for j, after := range initial {
			if i%3 == 1 {
				before = strings.TrimSuffix(before, "\n")
			}
			if j%4 == 2 {
				after = strings.TrimSuffix(after, "\n")
			}
			assertCompactLineTrace(t, before, after, 0)
		}
	}
	rng := rand.New(rand.NewPCG(984013, 984014))
	gen := func() string {
		var b strings.Builder
		words := []string{"one\n", "\r\n", "A\n", "A\n", "猫😀\n", "\xff\n", "\n", "    \n"}
		for i := rng.IntN(30); i > 0; i-- {
			b.WriteString(words[rng.IntN(len(words))])
		}
		if rng.IntN(3) == 0 {
			return strings.TrimSuffix(b.String(), "\n")
		}
		return b.String()
	}
	for i := 0; i < 12000; i++ {
		assertCompactLineTrace(t, gen(), gen(), 0)
	}
	for i := 0; i < 500; i++ {
		assertCompactLineTrace(t, gen(), gen(), 1+rng.IntN(32))
	}
}

func TestCompactLineTraceLimitsAndCancel(t *testing.T) {
	cases := []struct {
		name     string
		complete bool
	}{{"tiny", true}, {"sparse2", true}, {"sparse32", true}, {"spanning200", true}, {"dense500", true}, {"distanceReject", false}, {"disjoint", true}, {"identical", true}, {"cap1024", true}, {"cap1025", false}}
	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			a, b := tracePreviewFixture(tt.name)
			assertCompactLineTrace(t, a, b, 0)
			_, ok := lineEdits(context.Background(), a, b)
			if ok != tt.complete {
				t.Fatalf("complete=%t, want %t", ok, tt.complete)
			}
		})
	}
	assertCompactLineTrace(t, strings.Repeat("x\n", MaxDiffLines+1), "", 0)
	a, b := tracePreviewFixture("spanning200")
	for _, cancelAt := range []int{1, 2, 17, 199, 401, 402} {
		assertCompactLineTrace(t, a, b, cancelAt)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, ok := lineEdits(ctx, a, b); ok {
		t.Fatal("already-canceled preview completed")
	}
}

var tracePatchSink string
var traceCountSink int
var traceBoolSink bool

// Measure the plain-text portion of the repository preview without Git I/O.
// Both variants run the same bounded rendering; the rejected fixture never
// renders. Reversing variant order helps compare consecutive paired runs.
func BenchmarkCompactLineTracePipeline(b *testing.B) {
	type variant struct {
		name string
		run  func(context.Context, string, string) ([]diffLine, bool)
	}
	versions := []variant{{"original", fullWidthTraceLineEdits}, {"compact", lineEdits}}
	if os.Getenv("UC_DIFF_BENCH_REVERSE") == "1" {
		versions[0], versions[1] = versions[1], versions[0]
	}
	for _, key := range []string{"tiny", "sparse2", "sparse32", "spanning200", "dense500", "distanceReject", "disjoint", "identical"} {
		a, z := tracePreviewFixture(key)
		for _, v := range versions {
			b.Run(key+"/"+v.name, func(b *testing.B) {
				b.ReportAllocs()
				for b.Loop() {
					edits, ok := v.run(context.Background(), a, z)
					if !ok {
						if key != "distanceReject" {
							b.Fatal("unexpected budget rejection")
						}
						traceBoolSink = ok
						continue
					}
					if key == "distanceReject" {
						b.Fatal("distance cap unexpectedly accepted")
					}
					patch, add, del, truncated := renderLinePatch("plain.txt", edits, MaxDiffPatchBytes)
					tracePatchSink = patch
					traceCountSink = add + del
					traceBoolSink = truncated
				}
			})
		}
	}
}
