package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

// Panel dimensions below are outer dimensions, in terminal cells (including
// border and padding). Lip Gloss Width/Height exclude the border.
type panelSize struct{ cols, rows int }

func (p panelSize) inner() (int, int) {
	x, y := panelStyle.GetFrameSize()
	return p.cols - x, p.rows - y
}

func (p panelSize) render(content func(int, int) string) string {
	w, h := p.inner()
	if w < 1 || h < 1 {
		return ""
	}
	lines := windowTop(strings.Split(content(w, h), "\n"), h)
	for i := range lines {
		lines[i] = truncate(lines[i], w)
	}
	return panelStyle.Width(p.cols - panelStyle.GetHorizontalBorderSize()).
		Height(p.rows - panelStyle.GetVerticalBorderSize()).Render(strings.Join(lines, "\n"))
}

func bar(style lipgloss.Style, width int, text string) string {
	return style.Width(width).Render(truncate(text, width-style.GetHorizontalFrameSize()))
}

func terminalTooSmall(width, height int) bool { return width < 24 || height < 10 }
func resizeNotice(width, height int) string {
	if width <= 0 || height <= 0 {
		return ""
	}
	return ansi.Truncate("Resize terminal to continue", width, "")
}

type sessionLayout struct {
	messages, workspace, activity panelSize
	columns                       bool
}

func (m *Model) layout() sessionLayout {
	return m.layoutFor(m.focus)
}

func (m *Model) layoutFor(focus focusArea) sessionLayout {
	body := m.height - 4 // header, input, status and help each use one row
	// Only the focused pane fits in a short terminal; Tab still switches panes.
	if body < 14 {
		if focus == focusTools {
			return sessionLayout{activity: panelSize{m.width, body}}
		}
		return sessionLayout{messages: panelSize{m.width, body}}
	}
	if m.width >= 110 {
		const side, gap = 36, 2
		ws := min(10, body/3)
		return sessionLayout{
			messages:  panelSize{m.width - side - gap, body},
			workspace: panelSize{side, ws},
			activity:  panelSize{side, body - ws},
			columns:   true,
		}
	}
	// Divide one shared vertical budget instead of stacking two full-height
	// columns. On short screens reserve the rows for the actionable panes.
	ws := 0
	if body >= 18 {
		ws = min(8, max(4, body/5))
	}
	remaining := body - ws
	activity := remaining / 2
	if focus == focusTools {
		activity = remaining - remaining/3
	}
	return sessionLayout{
		messages:  panelSize{m.width, remaining - activity},
		workspace: panelSize{m.width, ws},
		activity:  panelSize{m.width, activity},
	}
}

// messageScroll counts wrapped rows from the bottom. History is ordered by
// durable ID. Only wrap the appended suffix when the reading anchor is intact.
func (m *Model) retainMessageScroll(next []session.Message) {
	if m.messageScroll == 0 || len(m.messages) == 0 {
		return
	}
	last := m.messages[len(m.messages)-1].ID
	if last <= 0 {
		return
	}
	start := len(next)
	for start > 0 && next[start-1].ID > last {
		start--
	}
	if start == 0 || next[start-1].ID < m.messages[0].ID {
		m.messageScroll = 0 // empty or disjoint ID ranges
		return
	}
	if next[start-1].ID != last {
		// The old tail disappeared. Overlapping ranges alone do not imply
		// shared messages: two sorted snapshots can have interleaved IDs.
		for i, j := 0, 0; i < len(m.messages) && j < start; {
			switch {
			case m.messages[i].ID == next[j].ID:
				m.preserveVisibleMessage(next)
				return
			case m.messages[i].ID < next[j].ID:
				i++
			default:
				j++
			}
		}
		m.messageScroll = 0
		return
	}
	// Keeping the old tail ID does not prove the rows below the reader are
	// unchanged: a same-session replacement can drop or rewrap an interior
	// message. Each message has at least one row, so at most scroll+1 tail
	// messages cover the lowest visible row. Avoid rewrapping this suffix
	// when its display inputs match; unchanged polls never count it twice.
	for n := 0; n < len(m.messages) && n <= m.messageScroll; n++ {
		if n >= start {
			break // Every retained row matched; only an old prefix was trimmed.
		}
		old, cur := m.messages[len(m.messages)-1-n], next[start-1-n]
		if old.ID != cur.ID || old.Role != cur.Role || old.Content != cur.Content {
			m.preserveVisibleMessage(next)
			return
		}
	}
	if start == len(next) {
		return
	}
	// On short terminals Tab can hide the pane while a poll is in flight.
	width, _ := m.layoutFor(focusInput).messages.inner()
	for _, msg := range next[start:] {
		m.messageScroll += len(wrappedMessageLines(msg, width))
	}
}

// A replaced history has a shared ID, but it need not be an ID the reader
// could see. Keep a surviving visible row at its old screen position.
// If the entire viewport predates the new first row, clamp to the start;
// otherwise an unrelated replacement keeps the previous offset.
func (m *Model) preserveVisibleMessage(next []session.Message) {
	pane := m.layout().messages
	if pane.rows == 0 {
		pane = m.layoutFor(focusInput).messages // short terminal with the message pane hidden
	}
	width, height := pane.inner()
	if width < 1 || height < 2 {
		return
	}

	below, j := 0, len(next)-1
	for i := len(m.messages) - 1; i >= 0 && below-m.messageScroll < height-1; i-- {
		msg := m.messages[i]
		for j >= 0 && next[j].ID > msg.ID {
			j--
		}
		if j < 0 {
			// All remaining old IDs precede the new history. If the rows
			// scanned so far were all below the viewport, even its lowest
			// row was trimmed. Show the new beginning rather than jumping
			// into the appended suffix when an unread message also changed.
			if below <= m.messageScroll {
				total := 0
				for _, retained := range next {
					total += len(wrappedMessageLines(retained, width))
				}
				m.messageScroll = max(0, total-(height-1))
			}
			return
		}
		rows := len(wrappedMessageLines(msg, width))
		if below+rows > m.messageScroll && next[j].ID == msg.ID {
			// The anchor is the lowest visible row of this old message. Count
			// its row from the start so edits that shorten it clamp to its end.
			row := rows - 1 - max(0, m.messageScroll-below)
			after := max(0, len(wrappedMessageLines(next[j], width))-1-row)
			for _, later := range next[j+1:] {
				after += len(wrappedMessageLines(later, width))
			}
			m.messageScroll = max(0, after-max(0, below-m.messageScroll))
			return
		}
		below += rows
	}
}

func (m *Model) renderBody() string {
	l := m.layout()
	messages := l.messages.render(m.renderMessages)
	activity := l.activity.render(m.renderActivity)
	workspace := l.workspace.render(m.renderWorkspace)
	side := activity
	if workspace != "" {
		side = lipgloss.JoinVertical(lipgloss.Left, workspace, activity)
	}
	if l.columns {
		return lipgloss.JoinHorizontal(lipgloss.Top, messages, "  ", side)
	}
	if side == "" {
		return messages
	}
	if messages == "" {
		return side
	}
	return lipgloss.JoinVertical(lipgloss.Left, messages, side)
}
