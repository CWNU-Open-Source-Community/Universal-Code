package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolrun"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

func TestModelPollsDurableRunEventsAndStopsAtTerminalState(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tui-events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	runService := application.NewRunService(st)
	_, run, err := runService.Create(ctx, application.CreateRunRequest{
		Goal: "refresh TUI from durable events", Profile: "code",
		Budget: domain.Budget{MaxTurns: 3, MaxToolCalls: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := runService.Start(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	model := newRunEventTestModel(t, st, run.SessionID)
	initial, found := model.CurrentRunProjection()
	if !found || initial.AgentCount != 1 || initial.EventSequence <= 0 {
		t.Fatalf("initial TUI projection is incomplete: %#v found=%t", initial, found)
	}
	if _, err := application.NewWorkItemService(st).Create(ctx, application.CreateWorkItemRequest{
		RunID: run.ID, Title: "event-driven refresh", Priority: "high",
	}); err != nil {
		t.Fatal(err)
	}

	tick := runEventPollTickMsg{runID: initial.RunID, missionID: initial.MissionID,
		afterSequence: initial.EventSequence}
	message := model.pollRunEventsCmd(tick)()
	result, ok := message.(runEventPollResultMsg)
	if !ok || result.err != nil || !result.changed || len(result.events) == 0 {
		t.Fatalf("event poll did not produce a projection refresh: %#v", message)
	}
	updated, next := model.Update(message)
	model = updated.(*Model)
	projection, _ := model.CurrentRunProjection()
	if next == nil || projection.EventSequence <= initial.EventSequence ||
		len(model.runContext.WorkItems) != 1 || !hasTUIEventType(model.runContext.Events,
		events.WorkItemCreatedEvent) {
		t.Fatalf("event refresh drifted: projection=%#v work=%#v events=%#v next=%#v",
			projection, model.runContext.WorkItems, model.runContext.Events, next)
	}

	if _, err := runService.Cancel(ctx, run.ID); err != nil {
		t.Fatal(err)
	}
	tick = runEventPollTickMsg{runID: projection.RunID, missionID: projection.MissionID,
		afterSequence: projection.EventSequence}
	updated, next = model.Update(model.pollRunEventsCmd(tick)())
	model = updated.(*Model)
	projection, _ = model.CurrentRunProjection()
	if next != nil || projection.Status != domain.RunCancelled || !model.runContext.Run.Terminal() {
		t.Fatalf("terminal event stream did not settle: projection=%#v next=%#v", projection, next)
	}
}

func TestRunEventRefreshKeepsActivitySelectionsByIdentity(t *testing.T) {
	view := runContext{
		Found: true, Run: domain.Run{ID: "run", Status: domain.RunRunning},
		WorkItems: []domain.WorkItem{{ID: "a", Title: "same"}, {ID: "b", Title: "same"}},
		Notes:     []domain.Note{{ID: "a", Title: "same", Content: "first"}, {ID: "b", Title: "same", Content: "second"}},
		ToolRounds: []domain.SupervisorToolRound{
			{Turn: 2, AttemptID: "retry", Round: 1}, {Turn: 2, AttemptID: "original", Round: 1},
		},
	}
	m := &Model{width: 80, height: 24, focus: focusTools, runContext: view, runStateStore: &midSnapshotTUIStore{}}
	for _, tab := range []activityView{activityWork, activityRounds, activityNotes} {
		m.setActivityView(tab)
		m.Update(tea.KeyMsg{Type: tea.KeyDown})
	}
	refresh := func() {
		tick := runEventPollTickMsg{runID: view.Run.ID, afterSequence: view.EventSequence}
		view.EventSequence++
		m.Update(runEventPollResultMsg{tick: tick, changed: true, result: actionResult{runContext: view}})
	}
	view.WorkItems = append([]domain.WorkItem{{ID: "urgent", Priority: domain.WorkItemPriorityCritical}}, view.WorkItems...)
	view.Notes = append([]domain.Note{{ID: "pinned", Pinned: true}}, view.Notes...)
	view.ToolRounds = append([]domain.SupervisorToolRound{{Turn: 3, AttemptID: "new", Round: 1}}, view.ToolRounds...)
	refresh()
	if m.selectedWorkItem != 2 || m.selectedNote != 2 || m.selectedRound != 2 {
		t.Fatalf("selection moved after insertion: work=%d note=%d round=%d", m.selectedWorkItem, m.selectedNote, m.selectedRound)
	}
	if body := m.renderNotes(40, 5); !strings.Contains(body, "second") || m.noteScroll != 2 || m.status != "selected b" {
		t.Fatalf("note detail and notice disagree: %q, %q", body, m.status)
	}

	// Losing a row at the page boundary should clamp the selection and its notice together.
	view.Notes = view.Notes[:2]
	refresh()
	if m.selectedNote != 1 || m.noteScroll != 1 || m.status != "selected a" {
		t.Fatalf("lost note: index=%d scroll=%d status=%q", m.selectedNote, m.noteScroll, m.status)
	}
	m.status = "message queued at sequence 7"
	view.Notes = nil
	refresh()
	if m.selectedNote != 0 || m.noteScroll != 0 || m.status != "message queued at sequence 7" {
		t.Fatalf("empty notes changed an unrelated receipt: index=%d scroll=%d status=%q", m.selectedNote, m.noteScroll, m.status)
	}
}

func TestRunEventRefreshDoesNotReplaceAnOpenFileDiff(t *testing.T) {
	ctx := t.Context()
	st, err := store.Open(filepath.Join(t.TempDir(), "tui-edit-refresh.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ws, err := workspace.NewManager(t.TempDir(), st).Init(ctx, "edit refresh")
	if err != nil {
		t.Fatal(err)
	}
	_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "follow a selected diff", Profile: "review", WorkspaceID: ws.ID,
		Budget: domain.Budget{MaxTurns: 4, MaxToolCalls: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	// Each proposal has a different ID and content for the same file.
	save := func(i int) {
		t.Helper()
		at := run.CreatedAt.Add(time.Duration(i) * time.Second)
		text := strings.Repeat(fmt.Sprintf("version %02d\n", i), 32)
		if _, err := st.SaveFileEdit(ctx, fileedit.Edit{
			ID: fmt.Sprintf("edit-%02d", i), SessionID: run.SessionID, WorkspaceID: ws.ID,
			Path: "same.txt", Status: fileedit.StatusProposed, OriginalText: "old", ProposedText: text,
			Diff: fileedit.UnifiedDiff("same.txt", "old", text), CreatedAt: at, UpdatedAt: at,
			OriginalHash: fileedit.HashText("old"), ProposedHash: fileedit.HashText(text),
		}); err != nil {
			t.Fatal(err)
		}
	}
	save(0)
	m := newRunEventTestModel(t, st, run.SessionID)
	m.ToggleFocus()
	m.setActivityView(activityEdits)
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m.Update(tea.KeyMsg{Type: tea.KeyDown})
	refresh := func() {
		t.Helper()
		tick := runEventPollTickMsg{runID: run.ID, missionID: run.MissionID, afterSequence: m.runContext.EventSequence}
		result := m.pollRunEventsCmd(tick)().(runEventPollResultMsg)
		if result.err != nil || !result.changed {
			t.Fatalf("poll did not refresh edits: %v", result.err)
		}
		m.Update(result)
	}
	save(1)
	refresh()
	if !m.editDetailOpen || m.selectedEdit != 1 || m.editDetailScroll != 1 || !strings.Contains(m.Snapshot(), "version 00") {
		t.Fatal("the selected diff or its scroll position changed when a newer proposal arrived")
	}
	for i := 2; i <= maxTUIFileEdits; i++ {
		save(i)
	}
	refresh()
	if !m.runContext.FileEditsTruncated || m.editDetailOpen || m.editDetailScroll != 0 ||
		!strings.Contains(m.status, "diff closed") {
		t.Fatalf("displaced diff: open=%t scroll=%d status=%q", m.editDetailOpen, m.editDetailScroll, m.status)
	}
	m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	if !m.editDetailOpen || m.editDetailScroll != 0 || !strings.Contains(m.Snapshot(), "version ") {
		t.Fatal("could not explicitly open a new diff from the refreshed list")
	}
}

func TestRunActivityRefreshDistinguishesSelectedAndDefaultFirstRows(t *testing.T) {
	view := runContext{
		Found: true, Run: domain.Run{ID: "run"},
		WorkItems:  []domain.WorkItem{{ID: "original"}},
		Notes:      []domain.Note{{ID: "original"}, {ID: "other"}},
		ToolRounds: []domain.SupervisorToolRound{{Turn: 1, AttemptID: "initial", Round: 1}},
	}
	m := &Model{runContext: view}
	m.setActivityView(activityNotes)
	m.SelectNextActivityItem()
	m.SelectPreviousActivityItem()
	m.setActivityView(activityWork)

	view.WorkItems = append([]domain.WorkItem{{ID: "new"}}, view.WorkItems...)
	view.Notes = append([]domain.Note{{ID: "new"}}, view.Notes...)
	view.ToolRounds = append([]domain.SupervisorToolRound{{Turn: 2, AttemptID: "later", Round: 1}}, view.ToolRounds...)
	m.applyActionResult(actionResult{runContext: view})
	if m.selectedWorkItem != 1 || m.selectedNote != 1 || m.selectedRound != 0 {
		t.Fatalf("current work=%d, explicitly selected note=%d, untouched round=%d", m.selectedWorkItem, m.selectedNote, m.selectedRound)
	}
}

func TestRunActivitySelectionsDoNotFollowASuccessorRun(t *testing.T) {
	view := runContext{
		Found: true, Run: domain.Run{ID: "old"},
		WorkItems:  []domain.WorkItem{{ID: "a"}, {ID: "b"}},
		Notes:      []domain.Note{{ID: "a"}, {ID: "b"}},
		ToolRounds: []domain.SupervisorToolRound{{Turn: 2, Round: 1}, {Turn: 1, Round: 1}},
		FileEdits:  []fileEditContext{{Preview: fileedit.Preview{ID: "edit"}}},
	}
	m := &Model{runContext: view, selectedWorkItem: 1, workItemScroll: 1, selectedNote: 1, noteScroll: 1, selectedRound: 1, roundScroll: 1}
	m.editDetailOpen, m.editDetailScroll = true, 1
	view.Run.ID = "new"
	const receipt = "message queued at sequence 7"
	m.applyActionResult(actionResult{runContext: view, status: receipt})
	if m.editDetailOpen || m.editDetailScroll != 0 || m.status != receipt {
		t.Fatal("the successor Run inherited a diff or lost its receipt")
	}
	if m.selectedWorkItem != 0 || m.workItemScroll != 0 || m.selectedNote != 0 || m.noteScroll != 0 || m.selectedRound != 0 || m.roundScroll != 0 {
		t.Fatal("the successor Run inherited a selection or scroll offset")
	}
}

func hasTUIEventType(values []events.Event, eventType string) bool {
	for _, value := range values {
		if value.Type == eventType {
			return true
		}
	}
	return false
}

func TestModelDiscardsStaleRunEventPollResult(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tui-stale-events.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "reject stale TUI event results", Profile: "review",
		Budget: domain.Budget{MaxTurns: 2, MaxToolCalls: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	model := newRunEventTestModel(t, st, run.SessionID)
	initial, _ := model.CurrentRunProjection()
	if _, err := application.NewNoteService(st).Create(ctx, application.CreateNoteRequest{
		RunID: run.ID, Title: "new state", Content: "must not be rolled back",
		Category: "observation", Visibility: "root",
	}); err != nil {
		t.Fatal(err)
	}
	tick := runEventPollTickMsg{runID: initial.RunID, missionID: initial.MissionID,
		afterSequence: initial.EventSequence}
	stale := model.pollRunEventsCmd(tick)()
	if err := model.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	before, _ := model.CurrentRunProjection()
	updated, next := model.Update(stale)
	model = updated.(*Model)
	after, _ := model.CurrentRunProjection()
	if next == nil || before != after || len(model.runContext.Notes) != 1 {
		t.Fatalf("stale poll result changed current state: before=%#v after=%#v notes=%#v",
			before, after, model.runContext.Notes)
	}
}

func TestModelPollUsesStableSnapshotBeyondOneEventBatch(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tui-event-batch.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "keep TUI tables aligned with the durable event tail", Profile: "review",
		Budget: domain.Budget{MaxTurns: 2, MaxToolCalls: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	model := newRunEventTestModel(t, st, run.SessionID)
	initial, _ := model.CurrentRunProjection()
	workItems := application.NewWorkItemService(st)
	for index := 0; index < tuiEventPollBatchSize+8; index++ {
		if _, err := workItems.Create(ctx, application.CreateWorkItemRequest{
			RunID: run.ID, Title: fmt.Sprintf("event batch item %02d", index),
			Priority: "normal",
		}); err != nil {
			t.Fatal(err)
		}
	}
	tick := runEventPollTickMsg{runID: initial.RunID, missionID: initial.MissionID,
		afterSequence: initial.EventSequence}
	message := model.pollRunEventsCmd(tick)()
	result, ok := message.(runEventPollResultMsg)
	if !ok || result.err != nil || len(result.events) != tuiEventPollBatchSize ||
		result.result.runContext.EventSequence <= result.events[len(result.events)-1].Sequence {
		t.Fatalf("test did not cross the event batch boundary: %#v", message)
	}
	updated, next := model.Update(message)
	model = updated.(*Model)
	projection, found := model.CurrentRunProjection()
	if !found || next == nil || projection.EventSequence != result.result.runContext.EventSequence ||
		len(model.runContext.WorkItems) != tuiEventPollBatchSize+8 ||
		model.runContext.Events[len(model.runContext.Events)-1].Sequence != projection.EventSequence {
		t.Fatalf("TUI applied a torn post-batch snapshot: projection=%#v result_tail=%d work=%d",
			projection, result.result.runContext.EventSequence, len(model.runContext.WorkItems))
	}
}

func TestModelRetriesWhenProjectionChangesMidSnapshot(t *testing.T) {
	ctx := context.Background()
	st, err := store.Open(filepath.Join(t.TempDir(), "tui-snapshot-retry.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "retry a changing TUI snapshot", Profile: "code",
		Budget: domain.Budget{MaxTurns: 2, MaxToolCalls: 4},
	})
	if err != nil {
		t.Fatal(err)
	}
	hooked := &midSnapshotTUIStore{SQLiteStore: st}
	hooked.mutate = func() error {
		_, err := application.NewWorkItemService(st).Create(ctx, application.CreateWorkItemRequest{
			RunID: run.ID, Title: "committed during snapshot", Priority: "normal",
		})
		return err
	}
	sess, err := st.GetSession(ctx, run.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	manager := session.NewManager(st, llm.NewDefaultRouter(), policy.NewDefaultChecker())
	model, err := NewModel(ctx, sess, manager,
		toolgateway.New(st, policy.NewDefaultChecker()).ToolRuns(), hooked)
	if err != nil {
		t.Fatal(err)
	}
	projection, found := model.CurrentRunProjection()
	latest, tailErr := st.LatestRunEventSequence(ctx, run.ID)
	if !found || tailErr != nil || len(model.runContext.WorkItems) != 1 ||
		projection.EventSequence != latest || hooked.listCalls < 2 {
		t.Fatalf("bounded snapshot retry failed: projection=%#v work=%#v latest=%d tailErr=%v calls=%d",
			projection, model.runContext.WorkItems, latest, tailErr, hooked.listCalls)
	}
}

func TestTUIEventValidationRejectsCrossScopeAndSequenceGap(t *testing.T) {
	run := domain.Run{ID: "run-one", MissionID: "mission-one"}
	first, err := events.New(run.ID, run.MissionID, events.RunCreatedEvent,
		"test", run.ID, map[string]any{"ok": true})
	if err != nil {
		t.Fatal(err)
	}
	first.Sequence = 2
	if err := validateTUIEventBatch(run, 0, []events.Event{first}); err == nil {
		t.Fatal("TUI accepted a sequence gap")
	}
	first.Sequence = 1
	first.MissionID = "mission-two"
	if err := validateTUIEventBatch(run, 0, []events.Event{first}); err == nil {
		t.Fatal("TUI accepted a cross-Mission event")
	}
	first.MissionID = run.MissionID
	first.Type = strings.Repeat("x", maxTUIEventLabelRunes+1)
	if err := validateTUIEventBatch(run, 0, []events.Event{first}); err == nil {
		t.Fatal("TUI accepted oversized event metadata")
	}
}

func TestReadOnlyActivityViewsCannotApproveTools(t *testing.T) {
	model := &Model{width: 80, height: 24, activityView: activityAgents, focus: focusTools,
		toolRuns: []toolrun.ToolRun{{ID: "tool-one", Status: toolrun.StatusProposed}}}
	updated, command := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'a'}})
	model = updated.(*Model)
	if command != nil || !strings.Contains(model.status, "read-only") {
		t.Fatalf("read-only activity triggered a tool action: command=%#v status=%q",
			command, model.status)
	}
}

func newRunEventTestModel(t *testing.T, st *store.SQLiteStore,
	sessionID string,
) *Model {
	t.Helper()
	ctx := context.Background()
	sess, err := st.GetSession(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	sessionManager := session.NewManager(st, llm.NewDefaultRouter(), policy.NewDefaultChecker())
	model, err := NewModel(ctx, sess, sessionManager,
		toolgateway.New(st, policy.NewDefaultChecker()).ToolRuns(), st)
	if err != nil {
		t.Fatal(err)
	}
	return model
}

type midSnapshotTUIStore struct {
	*store.SQLiteStore
	once      sync.Once
	mutate    func() error
	mutateErr error
	listCalls int
}

func (s *midSnapshotTUIStore) ListWorkItems(ctx context.Context,
	filter domain.WorkItemFilter,
) ([]domain.WorkItem, error) {
	items, err := s.SQLiteStore.ListWorkItems(ctx, filter)
	s.listCalls++
	if err != nil {
		return nil, err
	}
	s.once.Do(func() {
		if s.mutate != nil {
			s.mutateErr = s.mutate()
		}
	})
	if s.mutateErr != nil {
		return nil, s.mutateErr
	}
	return items, nil
}
