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

// messageViewport describes drawable content rows, excluding the pane title.
// A scroll offset is always bounded for the snapshot and viewport that own it,
// even if no paint happens between successive history updates.
type messageViewport struct{ width, visible int }

// bounded caps scroll against prefix plus a suffix whose rows are already
// known. Each prefix message contributes at least one row. Only wrap it if
// that lower bound does not yet prove the offset fits.
func (v messageViewport) bounded(prefix []session.Message, suffixRows, scroll int) int {
	if scroll == 0 || v.width < 1 || v.visible < 1 {
		return scroll
	}
	rows := len(prefix) + suffixRows
	for i := len(prefix) - 1; i >= 0 && rows-v.visible < scroll; i-- {
		rows += len(wrappedMessageLines(prefix[i], v.width)) - 1
	}
	return min(scroll, max(0, rows-v.visible))
}

func (m *Model) retainMessageScroll(next []session.Message) {
	if m.messageScroll == 0 {
		return // Follow the live tail without inspecting history.
	}
	// When the entire UI is replaced by the resize notice (including a
	// transient 0x0 size), keep anchoring in the last drawable viewport.
	v := m.scrollViewport
	if !terminalTooSmall(m.width, m.height) {
		pane := m.layout().messages
		if pane.rows == 0 {
			pane = m.layoutFor(focusInput).messages // hidden on a short terminal
		}
		width, height := pane.inner()
		v = messageViewport{width, height - 1}
	}
	if v != m.scrollViewport {
		// Resizing a hidden pane may change the old anchor before it is used.
		m.messageScroll = v.bounded(m.messages, 0, m.messageScroll)
	}
	m.scrollViewport = v
	if m.messageScroll != 0 {
		m.messageScroll = m.retainedMessageOffset(next, v)
	}
}

// Histories are ordered by durable ID. A retained reading anchor can usually
// be updated by comparing the old suffix and wrapping only the appended rows.
func (m *Model) retainedMessageOffset(next []session.Message, v messageViewport) int {
	if len(m.messages) == 0 {
		return 0
	}
	last := m.messages[len(m.messages)-1].ID
	if last <= 0 {
		return v.bounded(next, 0, m.messageScroll)
	}
	start := len(next)
	for start > 0 && next[start-1].ID > last {
		start--
	}
	if start == 0 || next[start-1].ID < m.messages[0].ID {
		return 0 // empty or disjoint ID ranges
	}
	if next[start-1].ID != last {
		// The old tail disappeared. Overlapping ranges alone do not imply
		// shared messages: two sorted snapshots can have interleaved IDs.
		for i, j := 0, 0; i < len(m.messages) && j < start; {
			switch {
			case m.messages[i].ID == next[j].ID:
				return m.visibleMessageOffset(next, v)
			case m.messages[i].ID < next[j].ID:
				i++
			default:
				j++
			}
		}
		return 0
	}
	// Compare enough tail messages to cover the lowest visible row. Edits
	// below it need a real anchor, not just the difference in message count.
	limit := min(len(m.messages), start)
	if start-v.visible >= m.messageScroll && m.messageScroll < limit {
		limit = m.messageScroll + 1 // The prefix count already proves the offset fits.
	}
	matched := 0
	for matched < limit {
		old, cur := m.messages[len(m.messages)-1-matched], next[start-1-matched]
		if old.ID != cur.ID || old.Role != cur.Role || old.Content != cur.Content {
			if matched <= m.messageScroll {
				return m.visibleMessageOffset(next, v)
			}
			break // Above the lowest visible row: only the upper bound can change.
		}
		matched++
	}
	added := 0
	for _, msg := range next[start:] {
		added += len(wrappedMessageLines(msg, v.width))
	}
	scroll := m.messageScroll + added
	if matched == len(m.messages) {
		return scroll // All old rows survived; the old offset was in bounds.
	}
	return v.bounded(next[:start], added, scroll)
}

// A replaced history has a shared ID, but it need not be an ID the reader
// could see. Keep a surviving visible row at its old screen position.
// If the entire viewport predates the new first row, clamp to the start;
// otherwise an unrelated replacement keeps the previous (bounded) offset.
func (m *Model) visibleMessageOffset(next []session.Message, v messageViewport) int {
	if v.width < 1 || v.visible < 1 {
		return m.messageScroll
	}
	below, j := 0, len(next)-1
	for i := len(m.messages) - 1; i >= 0 && below-m.messageScroll < v.visible; i-- {
		msg := m.messages[i]
		for j >= 0 && next[j].ID > msg.ID {
			j--
		}
		if j < 0 {
			// The entire old viewport was clipped; show the new beginning.
			if below <= m.messageScroll {
				total := 0
				for _, retained := range next {
					total += len(wrappedMessageLines(retained, v.width))
				}
				return max(0, total-v.visible)
			}
			break
		}
		rows := len(wrappedMessageLines(msg, v.width))
		if below+rows > m.messageScroll && next[j].ID == msg.ID {
			// Anchor the lowest visible row of this message from its start.
			// A shorter replacement clamps that row to its own last row.
			row := rows - 1 - max(0, m.messageScroll-below)
			anchorRows := len(wrappedMessageLines(next[j], v.width))
			laterRows := 0
			for _, later := range next[j+1:] {
				laterRows += len(wrappedMessageLines(later, v.width))
			}
			scroll := max(0, laterRows+max(0, anchorRows-1-row)-max(0, below-m.messageScroll))
			return v.bounded(next[:j], anchorRows+laterRows, scroll)
		}
		below += rows
	}
	return v.bounded(next, 0, m.messageScroll)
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
