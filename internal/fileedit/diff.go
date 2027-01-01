package fileedit

import (
	"fmt"
	"strings"
)

const (
	diffContextLines = 3
	diffBlockBytes   = 4 << 10
)

// UnifiedDiff emits one unified-style hunk. It finds the changed byte ranges
// in linear time and only materializes the patch.
func UnifiedDiff(path string, oldText string, newText string) string {
	prefix := commonLinePrefix(oldText, newText)
	suffix := commonLineSuffix(oldText[prefix:], newText[prefix:])
	oldEnd, newEnd := len(oldText)-suffix, len(newText)-suffix

	start := prefix
	for i := 0; i < diffContextLines && start > 0; i++ {
		start = strings.LastIndexByte(oldText[:start-1], '\n') + 1
	}
	end, trailing := oldEnd, 0
	for line := range strings.Lines(oldText[oldEnd:]) {
		end += len(line)
		trailing++
		if trailing == diffContextLines {
			break
		}
	}
	before, after := oldText[start:prefix], oldText[oldEnd:end]
	removed, added := oldText[prefix:oldEnd], newText[prefix:newEnd]
	startLine := strings.Count(oldText[:start], "\n")
	contextLines := diffLineCount(before) + trailing
	oldCount := contextLines + diffLineCount(removed)
	newCount := contextLines + diffLineCount(added)

	var out strings.Builder
	// Reserve the displayed text, one prefix per row, headers and missing-LF markers.
	payload := len(before) + len(removed) + len(added) + len(after)
	out.Grow(payload + oldCount + newCount - contextLines + 2*len(path) + 128)
	fmt.Fprintf(&out, "--- a/%s\n+++ b/%s\n@@ -%d,%d +%d,%d @@\n",
		path, path, rangeStart(startLine, oldCount), oldCount, rangeStart(startLine, newCount), newCount)
	writeDiffLines(&out, ' ', before)
	writeDiffLines(&out, '-', removed)
	writeDiffLines(&out, '+', added)
	writeDiffLines(&out, ' ', after)
	return out.String()
}

func redactedChangeDiff(path string) string {
	return fmt.Sprintf("--- a/%s\n+++ b/%s\n@@ -1,1 +1,1 @@\n-[existing sensitive content omitted]\n+[replacement content retained after redaction]\n", path, path)
}

// The shared prefix and suffix lengths are byte counts of complete physical
// lines. Comparing blocks skips long unchanged stretches before aligning to LF.
func commonLinePrefix(a, b string) int {
	i, limit := 0, min(len(a), len(b))
	for limit-i >= diffBlockBytes && a[i:i+diffBlockBytes] == b[i:i+diffBlockBytes] {
		i += diffBlockBytes
	}
	for i < limit && a[i] == b[i] {
		i++
	}
	if i == len(a) && i == len(b) {
		return i
	}
	return strings.LastIndexByte(a[:i], '\n') + 1
}

func commonLineSuffix(a, b string) int {
	i, j := len(a), len(b)
	for i >= diffBlockBytes && j >= diffBlockBytes && a[i-diffBlockBytes:i] == b[j-diffBlockBytes:j] {
		i -= diffBlockBytes
		j -= diffBlockBytes
	}
	for i > 0 && j > 0 && a[i-1] == b[j-1] {
		i--
		j--
	}
	if (i == 0 || a[i-1] == '\n') && (j == 0 || b[j-1] == '\n') {
		return len(a) - i
	}
	// A matching tail can start partway through a changed line on either side.
	_, complete, _ := strings.Cut(a[i:], "\n")
	return len(complete)
}

func diffLineCount(text string) int {
	n := strings.Count(text, "\n")
	if text != "" && !strings.HasSuffix(text, "\n") {
		n++
	}
	return n
}

func writeDiffLines(out *strings.Builder, prefix byte, text string) {
	for line := range strings.Lines(text) {
		out.WriteByte(prefix)
		out.WriteString(line)
		if !strings.HasSuffix(line, "\n") {
			out.WriteString("\n\\ No newline at end of file\n")
		}
	}
}

func rangeStart(zeroBased int, count int) int {
	if count == 0 {
		return 0
	}
	return zeroBased + 1
}
