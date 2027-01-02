package repository

import (
	"context"
	"fmt"
	"strings"
)

const (
	MaxDiffLines    = 100_000
	maxDiffDistance = 1024
	maxDiffWork     = 2_000_000
)

type diffLine struct {
	kind byte
	text string
}

// lineEdits runs a bounded Myers line diff. Budget exhaustion is explicit: a
// coarse replacement must never masquerade as a complete line-change count.
func lineEdits(ctx context.Context, before, after string) ([]diffLine, bool) {
	// A canceled preview needs neither the split lines nor the result buffer.
	// Keep the later checks for cancellation that happens during the diff.
	select {
	case <-ctx.Done():
		return nil, false
	default:
	}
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
	var trace [][]int
	middleLen := len(x) + len(y)
	if len(x) != 0 && len(y) != 0 && hasCommonLine(x, y) {
		var ok bool
		trace, ok = myersLineTrace(ctx, x, y)
		if !ok {
			return nil, false
		}
		// Each of the d edits consumes one line. The remaining lines pair
		// up, so the middle needs exactly d + (len(x)+len(y)-d)/2 slots.
		middleLen = (middleLen + len(trace)) / 2
	}
	result := make([]diffLine, prefix+middleLen+suffix)
	middle := result[prefix : prefix+middleLen]
	if trace == nil {
		for i, line := range x {
			middle[i] = diffLine{'-', line}
		}
		for i, line := range y {
			middle[len(x)+i] = diffLine{'+', line}
		}
	} else {
		backtrackLines(middle, x, y, trace)
	}
	if ctx.Err() != nil {
		return nil, false
	}
	for i, line := range a[:prefix] {
		result[i] = diffLine{' ', line}
	}
	for i, line := range a[len(a)-suffix:] {
		result[prefix+middleLen+i] = diffLine{' ', line}
	}
	return result, true
}

func diffLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.SplitAfter(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	return lines
}

func hasCommonLine(a, b []string) bool {
	// Keep the fallback set proportional to the shorter side.
	if len(a) > len(b) {
		a, b = b, a
	}
	// The common prefix is already gone. A single replacement, insertion
	// or deletion often leads straight back to a matching line. In that
	// case we can start Myers without indexing the rest of the file.
	if len(a) > 1 && (a[1] == b[1] || a[0] == b[1] || a[1] == b[0]) {
		return true
	}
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

// The completed trace has one row per edit, excluding the final frontier.
func myersLineTrace(ctx context.Context, a, b []string) ([][]int, bool) {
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
				return trace, true
			}
		}
		// Only -d, -d+2, ..., d can participate in backtracking.
		// Keep the live frontier unchanged and store just those cells.
		row := make([]int, d+1)
		for j := range row {
			row[j] = v[offset-d+2*j]
		}
		trace = append(trace, row)
	}
	return nil, false
}

// Backtracking visits the last edit first. Write directly into the final
// buffer in reverse order, preserving Myers' choice between tied paths.
func backtrackLines(edits []diffLine, a, b []string, trace [][]int) {
	x, y, i := len(a), len(b), len(edits)
	for depth := len(trace); depth > 0; depth-- {
		previous := trace[depth-1]
		k := x - y
		// At depth-1, column (depth+k)/2 is diagonal k+1; its left neighbor is k-1.
		col := (depth + k) / 2
		pk := k - 1
		if k == -depth || (k != depth && previous[col-1] < previous[col]) {
			pk = k + 1
		}
		px := previous[(depth-1+pk)/2]
		py := px - pk
		for x > px && y > py {
			x--
			y--
			i--
			edits[i] = diffLine{' ', a[x]}
		}
		i--
		if x == px {
			y--
			edits[i] = diffLine{'+', b[y]}
		} else {
			x--
			edits[i] = diffLine{'-', a[x]}
		}
	}
	for x > 0 && y > 0 {
		x--
		y--
		i--
		edits[i] = diffLine{' ', a[x]}
	}
}

// renderLinePatch counts the whole edit script, but writes only a bounded
// preview. Three context lines surround each independent hunk.
func renderLinePatch(path string, edits []diffLine, limit int) (string, int, int, bool) {
	added, deleted := 0, 0
	for _, line := range edits {
		switch line.kind {
		case '+':
			added++
		case '-':
			deleted++
		}
	}
	if added+deleted == 0 {
		return "", 0, 0, false
	}
	var out strings.Builder
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n", path, path)
	addedBefore, deletedBefore := 0, 0
	for i := 0; i < len(edits); {
		if edits[i].kind == ' ' {
			i++
			continue
		}
		start, last := max(0, i-3), i
		hunkAdded, hunkDeleted := 0, 0
		for j := i; j < len(edits) && j <= last+7; j++ {
			switch edits[j].kind {
			case ' ':
				continue
			case '+':
				hunkAdded++
			case '-':
				hunkDeleted++
			}
			last = j
		}
		end := min(len(edits), last+4)
		// Insertions take no space in the old file, deletions none in the new.
		// The context before a hunk contains no edits from earlier hunks.
		oldStart, newStart := start+1-addedBefore, start+1-deletedBefore
		oldCount, newCount := end-start-hunkAdded, end-start-hunkDeleted
		addedBefore += hunkAdded
		deletedBefore += hunkDeleted
		if oldCount == 0 {
			oldStart--
		}
		if newCount == 0 {
			newStart--
		}
		fmt.Fprintf(&out, "@@ -%d,%d +%d,%d @@\n", oldStart, oldCount, newStart, newCount)
		for j := start; j < end; j++ {
			line := edits[j]
			out.WriteByte(line.kind)
			// One byte past the limit is enough for boundPatch to detect
			// truncation, even when a single line spans the entire file.
			n := min(len(line.text), max(0, limit-out.Len()+1))
			out.WriteString(line.text[:n])
			if out.Len() <= limit && !strings.HasSuffix(line.text, "\n") {
				out.WriteString("\n\\ No newline at end of file\n")
			}
			if out.Len() > limit {
				patch, _ := boundPatch(out.String(), limit)
				return patch, added, deleted, true
			}
		}
		i = end
	}
	patch, truncated := boundPatch(out.String(), limit)
	return patch, added, deleted, truncated
}
