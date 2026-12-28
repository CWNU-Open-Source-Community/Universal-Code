package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

const (
	maxTUIPickerRuns       = 50
	maxTUIPickerSessions   = 50
	maxTUIPickerGoalBytes  = 64 * 1024
	maxTUIPickerTitleBytes = 16 * 1024
	maxTUIPickerRouteRunes = 256
)

type pickerView string

const (
	pickerRuns     pickerView = "runs"
	pickerSessions pickerView = "sessions"
)

type RunPickerStore interface {
	ListRuns(context.Context, domain.RunFilter) ([]domain.Run, error)
	ListSessionsPage(context.Context, int, int) ([]session.Session, error)
	GetMission(context.Context, string) (domain.Mission, error)
	GetSession(context.Context, string) (session.Session, error)
}

type runPickerItem struct {
	Run     domain.Run
	Mission domain.Mission
}

type Picker struct {
	sessionManager       *session.Manager
	toolManager          ToolManager
	workspaceStore       WorkspaceStore
	runStore             RunPickerStore
	activeCalls          ActiveCallController
	threadTurns          ThreadTurnSubmitter
	sessions             []session.Session
	runs                 []runPickerItem
	selected             int
	selectedRun          int
	sessionSelectionLost bool
	runSelectionLost     bool
	runsTruncated        bool
	sessionsTruncated    bool
	view                 pickerView
	workspaceID          string
	newTitle             string
	newRoute             string
	status               string
	width                int
	height               int
	hasTerminalSize      bool
	callPaint            *callPaint
}

func (p *Picker) WithThreadTurnSubmitter(submitter ThreadTurnSubmitter) *Picker {
	if p != nil {
		p.threadTurns = submitter
	}
	return p
}

func (p *Picker) WithActiveCallController(controller ActiveCallController) *Picker {
	if p != nil {
		p.activeCalls = controller
	}
	return p
}

func NewPicker(ctx context.Context, sessionManager *session.Manager, toolManager ToolManager, workspaceID string, title string, route string, workspaceStores ...WorkspaceStore) (*Picker, error) {
	var workspaceStore WorkspaceStore
	if len(workspaceStores) > 0 {
		workspaceStore = workspaceStores[0]
	}
	runStore, _ := any(workspaceStore).(RunPickerStore)
	view := pickerSessions
	status := "select a Session or press n for new"
	if runStore != nil {
		view = pickerRuns
		status = "select a Run or switch to Sessions"
	}
	picker := &Picker{
		sessionManager: sessionManager,
		toolManager:    toolManager,
		workspaceStore: workspaceStore,
		runStore:       runStore,
		workspaceID:    workspaceID,
		newTitle:       title,
		newRoute:       route,
		status:         status,
		view:           view,
		width:          100,
		height:         28,
	}
	if strings.TrimSpace(picker.newTitle) == "" {
		picker.newTitle = "TUI session"
	}
	if strings.TrimSpace(picker.newRoute) == "" {
		picker.newRoute = "learn"
	}
	if err := picker.Refresh(ctx); err != nil {
		return nil, err
	}
	return picker, nil
}

func (p *Picker) Init() tea.Cmd {
	return nil
}

func (p *Picker) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		p.width = msg.Width
		p.height = msg.Height
		p.hasTerminalSize = msg.Width > 0 && msg.Height > 0
	case tea.KeyMsg:
		if terminalTooSmall(p.width, p.height) && msg.Type != tea.KeyCtrlC {
			return p, nil
		}
		switch msg.String() {
		case "ctrl+c", "esc", "q":
			return p, tea.Quit
		case "tab", "left", "h", "right", "l":
			p.ToggleView()
			return p, nil
		case "ctrl+r", "r":
			if err := p.Refresh(context.Background()); err != nil {
				p.status = "error: " + err.Error()
			} else {
				p.setViewStatus("refreshed")
			}
			return p, nil
		case "up", "k":
			p.SelectPrevious()
			return p, nil
		case "down", "j":
			p.SelectNext()
			return p, nil
		case "n":
			model, err := p.NewSessionModel(context.Background())
			if err != nil {
				p.status = "error: " + err.Error()
				return p, nil
			}
			return model, model.Init()
		case "enter":
			var model *Model
			var err error
			if p.view == pickerRuns {
				model, err = p.SelectedRunModel(context.Background())
			} else {
				model, err = p.SelectedSessionModel(context.Background())
			}
			if err != nil {
				p.status = "error: " + err.Error()
				return p, nil
			}
			return model, model.Init()
		}
	}
	return p, nil
}

// Bubble Tea does not resend the last WindowSizeMsg when replacing the picker
// model. Initialize the conversation from the actual measured terminal.
func (p *Picker) configureModel(model *Model) *Model {
	model.callPaint = p.callPaint
	model.hasTerminalSize = p.hasTerminalSize
	model.resize(p.width, p.height)
	return model.WithActiveCallController(p.activeCalls).WithThreadTurnSubmitter(p.threadTurns)
}

func (p *Picker) View() string {
	return p.Snapshot()
}

func (p *Picker) Snapshot() string {
	width, height := p.width, p.height
	if terminalTooSmall(width, height) {
		return resizeNotice(width, height)
	}
	render := p.renderSessions
	if p.view == pickerRuns {
		render = p.renderRuns
	}
	return lipgloss.JoinVertical(lipgloss.Left,
		bar(headerStyle, width, "Universal-Code  "+string(p.view)),
		panelSize{width, height - 3}.render(render), bar(statusStyle, width, p.status),
		bar(footerStyle, width, pickerFooterHelp(width)))
}

func (p *Picker) Refresh(ctx context.Context) error {
	var sessions []session.Session
	var err error
	var sessionsTruncated, runsTruncated bool
	var items []runPickerItem
	if p.runStore != nil {
		sessions, err = p.runStore.ListSessionsPage(ctx, 0, maxTUIPickerSessions+1)
	} else {
		sessions, err = p.sessionManager.List(ctx)
	}
	if err != nil {
		return err
	}
	if len(sessions) > maxTUIPickerSessions {
		sessionsTruncated = true
		sessions = sessions[:maxTUIPickerSessions]
	}
	for _, sess := range sessions {
		if err := validateTUIPickerSession(sess); err != nil {
			return err
		}
	}
	if p.runStore != nil {
		runs, err := p.runStore.ListRuns(ctx, domain.RunFilter{Limit: maxTUIPickerRuns + 1})
		if err != nil {
			return err
		}
		if len(runs) > maxTUIPickerRuns {
			runsTruncated = true
			runs = runs[:maxTUIPickerRuns]
		}
		items = make([]runPickerItem, 0, len(runs))
		for _, run := range runs {
			if err := run.Validate(); err != nil || !boundedTUIIdentity(run.ID) ||
				!boundedTUIIdentity(run.MissionID) || !boundedTUIIdentity(run.SessionID) ||
				!validTUIEventText(run.Config.ModelRoute, maxTUIPickerRouteRunes, false) {
				return errors.New("TUI Run picker received an invalid Run")
			}
			mission, err := p.runStore.GetMission(ctx, run.MissionID)
			if err != nil {
				return err
			}
			if err := mission.Validate(); err != nil || mission.ID != run.MissionID ||
				!boundedTUIIdentity(mission.ID) || len(mission.Goal) > maxTUIPickerGoalBytes ||
				!utf8.ValidString(mission.Goal) {
				return errors.New("TUI Run picker received an invalid Mission binding")
			}
			items = append(items, runPickerItem{Run: run, Mission: mission})
		}
	}
	// Publish only after both lists and all Mission bindings have validated.
	// A partially reloaded list must not change the target of Enter.
	p.selected, p.sessionSelectionLost = refreshedSelection(p.sessions, sessions, p.selected, p.sessionSelectionLost, func(s session.Session) string { return s.ID })
	p.selectedRun, p.runSelectionLost = refreshedSelection(p.runs, items, p.selectedRun, p.runSelectionLost, func(r runPickerItem) string { return r.Run.ID })
	p.sessions, p.runs = sessions, items
	p.sessionsTruncated, p.runsTruncated = sessionsTruncated, runsTruncated
	return nil
}

func refreshedSelection[T any](before, after []T, selected int, wasLost bool, id func(T) string) (int, bool) {
	if wasLost {
		return 0, true
	}
	if len(before) == 0 {
		return 0, false // first load, before a selection existed
	}
	selectedID := id(before[selected])
	for i, item := range after {
		if id(item) == selectedID {
			return i, false
		}
	}
	// The old item was removed or fell outside the bounded page. Do not
	// silently substitute another row, even on subsequent refreshes.
	return 0, true
}

func (p *Picker) setViewStatus(status string) {
	if (p.view == pickerRuns && len(p.runs) != 0 && p.runSelectionLost) ||
		(p.view == pickerSessions && len(p.sessions) != 0 && p.sessionSelectionLost) {
		status += ": previous selection no longer listed; select with j/k"
	}
	p.status = status
}

func (p *Picker) ToggleView() {
	if p.runStore == nil {
		p.view = pickerSessions
		p.status = "Run list unavailable; showing Sessions"
		return
	}
	if p.view == pickerRuns {
		p.view = pickerSessions
	} else {
		p.view = pickerRuns
	}
	p.setViewStatus("picker view: " + string(p.view))
}

func (p *Picker) SelectNext() { p.moveSelection(1) }

func (p *Picker) SelectPrevious() { p.moveSelection(-1) }

func (p *Picker) moveSelection(delta int) {
	if p.view == pickerRuns {
		if len(p.runs) == 0 {
			p.status = "no Runs; switch to Sessions or create one with the CLI"
			return
		}
		if p.runSelectionLost {
			p.runSelectionLost = false // both arrows explicitly select the first visible item
		} else {
			p.selectedRun = min(max(0, p.selectedRun+delta), len(p.runs)-1)
		}
		p.status = "selected " + p.runs[p.selectedRun].Run.ID
		return
	}
	if len(p.sessions) == 0 {
		p.status = "no sessions; press n for new"
		return
	}
	if p.sessionSelectionLost {
		p.sessionSelectionLost = false
	} else {
		p.selected = min(max(0, p.selected+delta), len(p.sessions)-1)
	}
	p.status = "selected " + p.sessions[p.selected].ID
}

func (p *Picker) SelectedSessionModel(ctx context.Context) (*Model, error) {
	if len(p.sessions) == 0 {
		return nil, fmt.Errorf("no sessions to open; press n to create one")
	}
	if p.sessionSelectionLost {
		return nil, errors.New("previous Session no longer listed; select with j/k before opening")
	}
	model, err := NewModel(ctx, p.sessions[p.selected], p.sessionManager, p.toolManager, p.workspaceStore)
	if err != nil {
		return nil, err
	}
	return p.configureModel(model), nil
}

func (p *Picker) SelectedRunModel(ctx context.Context) (*Model, error) {
	if p.runStore == nil {
		return nil, errors.New("Run list is unavailable")
	}
	if len(p.runs) == 0 {
		return nil, errors.New("no Runs to open; switch to Sessions or create a Run with the CLI")
	}
	if p.runSelectionLost {
		return nil, errors.New("previous Run no longer listed; select with j/k before opening")
	}
	run := p.runs[p.selectedRun].Run
	sess, err := p.runStore.GetSession(ctx, run.SessionID)
	if err != nil {
		return nil, err
	}
	if sess.ID != run.SessionID {
		return nil, errors.New("selected Run has an inconsistent Session binding")
	}
	model, err := NewModel(ctx, sess, p.sessionManager, p.toolManager, p.workspaceStore)
	if err != nil {
		return nil, err
	}
	if projection, found := model.CurrentRunProjection(); !found || projection.RunID != run.ID {
		return nil, errors.New("selected Run did not resolve to the expected TUI projection")
	}
	return p.configureModel(model), nil
}

func (p *Picker) NewSessionModel(ctx context.Context) (*Model, error) {
	sess, err := p.sessionManager.Create(ctx, p.workspaceID, p.newTitle, p.newRoute)
	if err != nil {
		return nil, err
	}
	model, err := NewModel(ctx, sess, p.sessionManager, p.toolManager, p.workspaceStore)
	if err != nil {
		return nil, err
	}
	return p.configureModel(model), nil
}

func (p *Picker) renderSessions(width int, height int) string {
	lines := []string{"Runs [Sessions]"}
	if len(p.sessions) == 0 {
		lines = append(lines, "none")
		lines = append(lines, "")
		lines = append(lines, "Press n to create a new session.")
		return strings.Join(lines, "\n")
	}
	budget := height - 1
	if p.sessionsTruncated {
		budget--
	}
	rows := func(i int) int {
		if p.sessions[i].WorkspaceID != "" {
			return 2
		}
		return 1
	}
	start, used := p.selected, rows(p.selected)
	for start > 0 && used+rows(start-1) <= budget {
		start--
		used += rows(start)
	}
	for i := start; i < len(p.sessions) && len(lines)+rows(i) <= budget+1; i++ {
		sess := p.sessions[i]
		marker := " "
		if !p.sessionSelectionLost && i == p.selected {
			marker = ">"
		}
		lines = append(lines, truncate(fmt.Sprintf("%s %s  %s  %s", marker, sess.ID, sess.Route, sess.Title), width))
		if sess.WorkspaceID != "" {
			lines = append(lines, truncate("  workspace: "+sess.WorkspaceID, width))
		}
	}
	if p.sessionsTruncated {
		lines = append(lines, fmt.Sprintf("showing latest %d Sessions", maxTUIPickerSessions))
	}
	return strings.Join(lines, "\n")
}

func pickerFooterHelp(width int) string {
	if width < 96 {
		return "Tab Runs/Sessions | Enter | n new | j/k | r | q/Esc"
	}
	return "Tab/h/l Runs/Sessions | Enter open | n new Session | j/k select | r refresh | q/Esc quit"
}

func validateTUIPickerSession(sess session.Session) error {
	if err := sess.Validate(); err != nil || !boundedTUIIdentity(sess.ID) ||
		(sess.WorkspaceID != "" && !boundedTUIIdentity(sess.WorkspaceID)) ||
		!utf8.ValidString(sess.Title) || len(sess.Title) > maxTUIPickerTitleBytes ||
		!validTUIEventText(sess.Route, maxTUIPickerRouteRunes, false) {
		return errors.New("TUI picker received an invalid or unbounded Session")
	}
	return nil
}

func (p *Picker) renderRuns(width int, height int) string {
	lines := []string{"[Runs] Sessions"}
	if len(p.runs) == 0 {
		lines = append(lines, "none")
		lines = append(lines, "")
		lines = append(lines, "Switch to Sessions or create an interactive Run with the CLI for queued follow-ups.")
		return strings.Join(lines, "\n")
	}
	visible := max(1, (height-2)/2)
	start := 0
	if p.selectedRun >= visible {
		start = p.selectedRun - visible + 1
	}
	end := min(len(p.runs), start+visible)
	for index := start; index < end; index++ {
		item := p.runs[index]
		marker := " "
		if !p.runSelectionLost && index == p.selectedRun {
			marker = ">"
		}
		lines = append(lines, truncate(fmt.Sprintf("%s %s  %s  %s", marker,
			item.Run.ID, item.Run.Status, item.Mission.Profile), width))
		lines = append(lines, truncate("  "+singleLine(item.Mission.Goal), width))
	}
	if p.runsTruncated {
		lines = append(lines, fmt.Sprintf("showing latest %d Runs", maxTUIPickerRuns))
	}
	return strings.Join(windowTop(lines, height+1), "\n")
}

func RunPicker(picker *Picker) error {
	output := newCallOutput()
	picker.callPaint = output.paint
	final, err := tea.NewProgram(picker, tea.WithAltScreen(), tea.WithOutput(output)).Run()
	if model, ok := final.(*Model); ok {
		model.closeLiveSubscription()
	}
	return err
}
