package tui

import (
	"fmt"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/textinput"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

func TestMessageWindowReflow(t *testing.T) {
	history := []session.Message{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: strings.Repeat("旧港口\r\nold town 🎨 ", 30)},
		{Role: "user", Content: "  "},
		{Role: "assistant", Content: strings.Repeat("Notes   - Check src/note-editor/views/summary.go. ", 6)},
		{Role: "assistant", Content: strings.Repeat("河畔公园\tand a café ", 10)},
		{Role: "user", Content: "last"},
	}
	for _, messages := range [][]session.Message{nil, history[:1], history} {
		m := Model{messages: messages}
		scroll := 0
		for _, size := range [][2]int{{36, 16}, {80, 24}, {132, 40}, {36, 16}} {
			m.width, m.height = size[0], size[1]
			width, height := m.layout().messages.inner()
			visible := height - 1
			// Reference the full history, including messages outside the window.
			var all []string
			for _, msg := range messages {
				all = append(all, wrap(msg.Role+": "+singleLine(msg.Content), width)...)
			}
			if len(all) == 0 {
				all = []string{"no messages"}
			}
			// Repaint after resizing, then scroll in both directions and past the top.
			for _, delta := range []int{0, -1000, 1, 8, -1, -8, 1000} {
				scroll = min(max(0, scroll+delta), max(0, len(all)-visible))
				if delta != 0 {
					m.ScrollMessages(delta)
					if m.messageScroll != scroll {
						t.Fatalf("scroll at %v after %+d: got %d, want %d", size, delta, m.messageScroll, scroll)
					}
				}
				got := m.renderMessages(width, height)
				title := "Messages"
				if scroll > 0 {
					title = fmt.Sprintf("Messages (scroll %d)", scroll)
				}
				end := len(all) - scroll
				want := strings.Join(append([]string{title}, all[max(0, end-visible):end]...), "\n")
				if got != want || m.messageScroll != scroll {
					t.Fatalf("window at %v after %+d: got %q, want %q", size, delta, got, want)
				}
			}
		}
	}
}

func BenchmarkMessageWindow(b *testing.B) {
	var messages []session.Message
	for i := 1; i <= 4; i++ {
		messages = append(messages,
			session.Message{Role: "user", Content: fmt.Sprintf("请概括第 %d 章的要点，以列表形式展示。", i)},
			session.Message{Role: "assistant", Content: strings.Repeat("港口的变化与城市规划有关。 The old docks are now a public park.\n", 20)})
	}
	for _, name := range []string{"short", "tail", "top", "frame", "pageUp", "ascii"} {
		b.Run(name, func(b *testing.B) {
			m := Model{width: 80, height: 24, input: textinput.New(), messages: messages}
			if name == "short" {
				m.messages = []session.Message{{Role: "user", Content: "Hello"}, {Role: "assistant", Content: "你好"}}
			}
			if name == "ascii" {
				const item = "- Save your work before switching projects. - The next item should include the editor toolbar. "
				m.messages = []session.Message{{Role: "assistant", Content: strings.Repeat(item, (12<<10)/len(item))}}
			}
			width, height := m.layout().messages.inner()
			b.ReportAllocs()
			for b.Loop() {
				switch name {
				case "pageUp":
					m.messageScroll = 0
					m.ScrollMessages(8)
					m.View()
				case "frame":
					m.View()
				case "top":
					m.messageScroll = 1000
					m.renderMessages(width, height)
				default:
					m.renderMessages(width, height)
				}
			}
		})
	}
}
