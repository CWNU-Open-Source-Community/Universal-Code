package tui

import (
	"fmt"
	"regexp"
	"slices"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestPageKeysKeepEveryRowReachable(t *testing.T) {
	var rows []string
	var messages []session.Message
	for i := range 28 {
		row := fmt.Sprintf("row-%02d", i)
		rows = append(rows, row)
		messages = append(messages, session.Message{Role: "user", Content: row})
	}
	label := regexp.MustCompile(`row-[0-9]+`)
	for _, tc := range []struct {
		name   string
		focus  focusArea
		diff   bool
		reason string
	}{
		{"messages", focusInput, false, ""},
		{"side focus", focusTools, false, ""},
		{"diff", focusInput, true, ""},
		{"diff with reason", focusInput, true, "Preview"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := Model{input: textinput.New(), focus: tc.focus, messages: messages, editDetailOpen: tc.diff}
			keys := []tea.KeyType{tea.KeyPgUp, tea.KeyPgDown}
			if tc.diff {
				m.runContext.FileEdits = []fileEditContext{{DiffLines: rows}}
				m.runContext.FileEdits[0].Preview.Reason = tc.reason
				slices.Reverse(keys) // Diffs start at the top, messages at the bottom.
			}
			frame := func() []string { return label.FindAllString(ansi.Strip(m.View()), -1) }
			// Measure the rendered rows again after each resize, including the
			// one-row message viewport at 80x22 with activity focus.
			for _, size := range [][2]int{{80, 24}, {80, 22}, {40, 12}, {110, 18}} {
				m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
				if tc.focus == focusTools && size[1] == 12 {
					continue // Only the focused pane fits.
				}
				n := len(frame())
				if n == 0 || n >= len(rows) {
					t.Fatalf("%v: expected a partial page, got %d rows", size, n)
				}
				for _, key := range keys {
					for offset := 0; ; offset += min(8, n) {
						start := min(offset, len(rows)-n)
						if key == tea.KeyPgUp {
							start = len(rows) - n - start
						}
						want := rows[start : start+n]
						if got := frame(); !slices.Equal(got, want) {
							t.Fatalf("%v %s: got %v, want %v", size, key, got, want)
						}
						if offset >= len(rows)-n {
							break
						}
						m.Update(tea.KeyMsg{Type: key})
					}
				}
			}
		})
	}
}
