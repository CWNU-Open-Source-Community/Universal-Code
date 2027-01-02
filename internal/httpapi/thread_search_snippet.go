package httpapi

import (
	"strings"
	"unicode"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

const (
	threadSnippetLead  = 45
	threadSnippetWidth = 360
)

type threadSnippetQuery struct {
	text     []rune
	fallback []int
}

// NormalizeThreadTitleQuery already bounded the query and folded ASCII.
// Build one KMP prefix table per request for all the snippets on this page.
func newThreadSnippetQuery(query string) threadSnippetQuery {
	text := []rune(strings.Join(strings.Fields(query), " "))
	q := threadSnippetQuery{text: text, fallback: make([]int, len(text))}
	for i := 1; i < len(text); i++ {
		q.fallback[i] = q.advance(q.fallback[i-1], text[i])
	}
	return q
}

func (q threadSnippetQuery) advance(matched int, r rune) int {
	for matched > 0 && q.text[matched] != r {
		matched = q.fallback[matched-1]
	}
	if q.text[matched] == r {
		matched++
	}
	return matched
}

// Find the display start in the original text. One byte offset per recent
// normalized rune is enough to recover both the match and its leading context.
func (q threadSnippetQuery) start(content string) int {
	if len(q.text) == 0 {
		return 0
	}
	var offsets [threadSnippetLead + domain.MaxThreadTitleQueryRunes]int
	space := true
	total, matched := 0, 0
	for offset, r := range content {
		if unicode.IsSpace(r) {
			if space {
				continue
			}
			space = true
			r = ' '
		} else {
			space = false
			if r >= 'A' && r <= 'Z' {
				r += 'a' - 'A'
			}
		}
		offsets[total%len(offsets)] = offset
		total++
		matched = q.advance(matched, r)
		if matched == len(q.text) {
			if start := total - matched - threadSnippetLead; start > 0 {
				return offsets[start%len(offsets)]
			}
			break
		}
	}
	return 0
}

func (q threadSnippetQuery) snippet(content string) string {
	start := q.start(content)
	// The two omission marks are outside the text budget.
	var out [threadSnippetWidth + 2]rune
	n := 0
	if start > 0 {
		out[0] = '…'
		n++
	}
	end := n + threadSnippetWidth
	space := false
	for _, r := range content[start:] {
		// Delay a space until the next word to drop trailing whitespace.
		if unicode.IsSpace(r) {
			space = n > 0
			continue
		}
		if space && n < end {
			out[n] = ' '
			n++
		}
		if n == end {
			out[n] = '…'
			n++
			break
		}
		out[n] = r
		n++
		space = false
	}
	return string(out[:n])
}
