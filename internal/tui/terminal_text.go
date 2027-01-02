package tui

import (
	"strings"
	"unicode/utf8"

	"github.com/charmbracelet/x/ansi"
)

func truncate(value string, width int) string {
	value = terminalSafeText(value)
	if width <= 0 || len(value) <= width {
		return value
	}
	tail := "..."
	if width <= len(tail) {
		tail = ""
	}
	// An ASCII digit can start a two-cell keycap. Measure whole graphemes
	// and remember where the ellipsis would fit if the row overflows.
	end := 0
	for i := 0; i < len(value); {
		glyph, cells := ansi.FirstGraphemeCluster(value[i:], ansi.GraphemeWidth)
		if cells > width {
			return value[:end] + tail
		}
		width -= cells
		i += len(glyph)
		if width >= len(tail) {
			end = i
		}
	}
	return value
}

func singleLine(value string) string {
	return strings.Join(strings.Fields(terminalSafeText(value)), " ")
}

// Copy printable spans only when a row needs a replacement.
func terminalSafeText(value string) string {
	var out strings.Builder
	from := 0
	for i, char := range value {
		if char >= 0x20 && char != 0x7f && char != utf8.RuneError {
			continue
		}
		if from == 0 {
			out.Grow(len(value))
		}
		out.WriteString(value[from:i])
		from = i + 1
		switch char {
		case '\n', '\r', '\t':
			out.WriteByte(' ')
		case utf8.RuneError:
			// A literal replacement rune spans three bytes, a malformed byte one.
			_, count := utf8.DecodeRuneInString(value[i:])
			out.WriteRune(char)
			from = i + count
		default:
			const hex = "0123456789ABCDEF"
			out.WriteString(`\u00`)
			out.WriteByte(hex[char>>4])
			out.WriteByte(hex[char&15])
		}
	}
	if from == 0 {
		return value
	}
	out.WriteString(value[from:])
	return out.String()
}
