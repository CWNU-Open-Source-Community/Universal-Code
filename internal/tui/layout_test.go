package tui

import (
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolrun"
)

func checkTerminalFrame(t *testing.T, frame string, width, height int, wants ...string) {
	t.Helper()
	lines := strings.Split(frame, "\n")
	if len(lines) > height {
		t.Errorf("terminal %dx%d: frame has %d rows", width, height, len(lines))
	}
	if !utf8.ValidString(frame) {
		t.Fatal("invalid UTF-8")
	}
	for i, line := range lines {
		if got := ansi.StringWidth(line); got > width {
			t.Errorf("terminal %dx%d: row %d has width %d: %q", width, height, i, got, line)
			break
		}
	}
	for _, want := range wants {
		if !strings.Contains(ansi.Strip(frame), want) {
			t.Errorf("missing %q:\n%s", want, frame)
		}
	}
}

func TestSessionFitsWindowThroughPickerAndResize(t *testing.T) {
	st, err := store.Open(filepath.Join(t.TempDir(), "terminal.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	sm := session.NewManager(st, llm.NewDefaultRouter(), policy.NewDefaultChecker())
	p, err := NewPicker(t.Context(), sm, toolrun.NewManager(st, policy.NewDefaultChecker()), "工作区", "示例", "learn")
	if err != nil {
		t.Fatal(err)
	}
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	checkTerminalFrame(t, p.View(), 80, 24, "Universal-Code", "Sessions", "n new")
	// The picker becomes the session without another WindowSizeMsg.
	next, _ := p.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'n'}})
	m, ok := next.(*Model)
	if !ok {
		t.Fatal("picker failed to open session")
	}
	checkTerminalFrame(t, m.View(), 80, 24, "session=", "Messages", "Workspace", "Tool Runs", "Tab")
	var messages []session.Message
	for i := 0; i < 20; i++ {
		messages = append(messages, session.Message{Role: "user", Content: fmt.Sprintf("条目%02d %s", i, strings.Repeat("内容", 20))})
	}
	m.messages = messages
	const tail = "草稿尾"
	draft := strings.Repeat("数据", 60) + tail
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(draft)})
	for _, s := range []tea.WindowSizeMsg{{Width: 132, Height: 40}, {Width: 60, Height: 22}, {Width: 80, Height: 24}, {Width: 96, Height: 32}, {Width: 132, Height: 40}} {
		m.Update(s)
		frame := m.View()
		checkTerminalFrame(t, frame, s.Width, s.Height, "session=", "Messages", "条目19", "Workspace", "Tool Runs", tail, "focus=input")
		sideBySide := false
		for _, line := range strings.Split(frame, "\n") {
			if strings.Contains(line, "Messages") && strings.Contains(line, "Workspace") {
				sideBySide = true
				break
			}
		}
		if sideBySide != (s.Width >= 110) {
			t.Errorf("unexpected column layout at width %d", s.Width)
		}
	}
	// The very first message remains reachable even though its wrapping at
	// this width differs from the old fixed 80-column scrolling estimate.
	m.Update(tea.WindowSizeMsg{Width: 36, Height: 16})
	for i := 0; i < 40; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyPgUp})
	}
	checkTerminalFrame(t, m.View(), 36, 16, "条目00", tail)
	for i := 0; i < 8; i++ {
		m.toolRuns = append(m.toolRuns, toolrun.ToolRun{ID: fmt.Sprintf("工具-%d", i), Status: toolrun.StatusProposed, Command: "echo 示例"})
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	for i := 0; i < 7; i++ {
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	checkTerminalFrame(t, m.View(), 36, 16, "Tool Runs (focused)", "> proposed 工具-7")
	m.Update(tea.KeyMsg{Type: tea.KeyRight})
	checkTerminalFrame(t, m.View(), 36, 16, "Plan / Delivery", "[Plan]")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	if m.input.Value() != draft {
		t.Fatal("resizing or switching panes changed the draft")
	}
	// Keep a cursor in the middle of a CJK draft visible when narrowing,
	// not just a cursor at the end of the line.
	m.Update(tea.WindowSizeMsg{Width: 132, Height: 40})
	pos := len([]rune(draft)) - 18
	m.input.SetCursor(pos)
	m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("#")})
	m.Update(tea.KeyMsg{Type: tea.KeyLeft}) // cursor is now on the marker
	m.Update(tea.WindowSizeMsg{Width: 30, Height: 14})
	checkTerminalFrame(t, m.View(), 30, 14, "#")
	m.input.CursorEnd()
	editedDraft := m.input.Value()
	m.Update(tea.WindowSizeMsg{Width: 15, Height: 4})
	checkTerminalFrame(t, m.View(), 15, 4, "Resize terminal")
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if m.input.Value() != editedDraft {
		t.Fatal("hidden terminal input was submitted")
	}
	m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	checkTerminalFrame(t, m.View(), 80, 24, "Messages", tail)
}

func TestSmallTerminalPickerSelectionAndDiff(t *testing.T) {
	p := &Picker{width: 60, height: 16, view: pickerSessions}
	for i := 0; i < 28; i++ {
		p.sessions = append(p.sessions, session.Session{ID: fmt.Sprintf("sess-%02d", i), Title: "中文标题", WorkspaceID: "目录"})
	}
	p.selected = 27
	checkTerminalFrame(t, p.View(), 60, 16, "> sess-27", "中文标题", "workspace: 目录")
	m := &Model{editDetailOpen: true, width: 40, height: 12, runContext: runContext{FileEdits: []fileEditContext{{
		Preview:   fileedit.Preview{ID: "edit-1", Path: "路径.go", Reason: "有改动"},
		DiffLines: []string{"第一行", "第二行", "第三行", "第四行", "第五行"},
	}}}}
	checkTerminalFrame(t, m.View(), 40, 12, "read-only diff", "第一行")
	m.Update(tea.KeyMsg{Type: tea.KeyPgDown})
	checkTerminalFrame(t, m.View(), 40, 12, "第五行")
}

func TestSmallTerminalSwitchesPanesWhileBusy(t *testing.T) {
	m, _ := newActiveCallTestModel(t)
	m.Update(tea.WindowSizeMsg{Width: 36, Height: 16})
	m.busy = true
	m.input.SetValue("next message")
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	checkTerminalFrame(t, m.View(), 36, 16, "Tool Runs (focused)")
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatal("Enter started an action on the busy activity pane")
	}
	m.Update(tea.KeyMsg{Type: tea.KeyTab})
	checkTerminalFrame(t, m.View(), 36, 16, "Messages", "next message")
	if !m.busy || m.focus != focusInput || m.input.Value() != "next message" {
		t.Fatal("switching panes interrupted the action or changed the draft")
	}
}

func TestActivityPanelKeepsSelectedFindingVisible(t *testing.T) {
	m := &Model{width: 80, height: 26, focus: focusTools, activityView: activityFindings}
	m.runContext.Found = true
	for i := 1; i <= 5; i++ {
		m.runContext.FindingReports = append(m.runContext.FindingReports, domain.FindingReportSummary{
			ID: fmt.Sprintf("report-%d", i), Status: domain.FindingReportGenerated, FindingCount: i,
		})
	}
	m.selectedFinding = 4
	panel := m.layout().activity
	checkTerminalFrame(t, panel.render(m.renderActivity), panel.cols, panel.rows, "> generated findings=5", "report=report-5")
}

func TestSmallTerminalKeepsCallCancellationAvailable(t *testing.T) {
	m, controller := newActiveCallTestModel(t)
	m.busy = true
	m.Update(tea.WindowSizeMsg{Width: 15, Height: 4})
	checkTerminalFrame(t, m.View(), 15, 4, "Ctrl+X: cancel")
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter}); cmd != nil {
		t.Fatal("Enter started an action with no visible input")
	}
	_, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	if cmd == nil {
		t.Fatal("small terminal swallowed cancellation")
	}
	m.Update(cmd())
	if controller.cancelCalls != 1 {
		t.Fatalf("expected one cancel, got %d", controller.cancelCalls)
	}
}
