package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"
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
	body := m.height - 4 // header, input, status and help each use one row
	// Only the focused pane fits in a short terminal; Tab still switches panes.
	if body < 14 {
		if m.focus == focusTools {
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
	if m.focus == focusTools {
		activity = remaining - remaining/3
	}
	return sessionLayout{
		messages:  panelSize{m.width, remaining - activity},
		workspace: panelSize{m.width, ws},
		activity:  panelSize{m.width, activity},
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
