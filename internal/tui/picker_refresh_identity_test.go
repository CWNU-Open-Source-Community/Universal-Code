package tui

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolrun"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/workspace"
)

// Exercise the same key/Enter path as the TUI, with a separate writer connected
// to the same SQLite database (a CLI command, or a second workbench).
func openPickerClients(t *testing.T) (*store.SQLiteStore, *store.SQLiteStore) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "picker.db")
	open := func() *store.SQLiteStore {
		st, err := store.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { st.Close() })
		return st
	}
	return open(), open()
}

func openRefreshPicker(t *testing.T, st *store.SQLiteStore, workspaceID string, stores ...WorkspaceStore) *Picker {
	t.Helper()
	sm := session.NewManager(st, llm.NewDefaultRouter(), policy.NewDefaultChecker())
	tm := toolrun.NewManager(st, policy.NewDefaultChecker())
	p, err := NewPicker(context.Background(), sm, tm, workspaceID, "test", "learn", stores...)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func createPickerRun(t *testing.T, writer *store.SQLiteStore, workspaceID, goal string) domain.Run {
	t.Helper()
	_, r, err := application.NewRunService(writer).Create(context.Background(), application.CreateRunRequest{
		Goal: goal, Profile: "review", WorkspaceID: workspaceID, Budget: domain.Budget{MaxTurns: 4, MaxToolCalls: 10},
	})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func pickerKey(t *testing.T, p *Picker, key tea.KeyType) tea.Model {
	t.Helper()
	m, _ := p.Update(tea.KeyMsg{Type: key})
	return m
}

func requireOpens(t *testing.T, p *Picker, sessID, runID string) {
	t.Helper()
	m, ok := pickerKey(t, p, tea.KeyEnter).(*Model)
	if !ok {
		t.Fatalf("Enter did not open selected item: %s", p.status)
	}
	if m.session.ID != sessID {
		t.Fatalf("Enter opened session %q, wanted %q", m.session.ID, sessID)
	}
	if runID != "" {
		if r, ok := m.CurrentRunProjection(); !ok || r.RunID != runID {
			t.Fatalf("Enter opened run %q, wanted %q", r.RunID, runID)
		}
	}
}

func TestPickerRefreshRetainsBothTabIdentities(t *testing.T) {
	ctx := context.Background()
	reader, writer := openPickerClients(t)
	ws, err := workspace.NewManager(t.TempDir(), writer).Init(ctx, "Picker")
	if err != nil {
		t.Fatal(err)
	}
	create := func(goal string) domain.Run { return createPickerRun(t, writer, ws.ID, goal) }
	oldest := create("first")
	middle := create("second")
	create("third")
	p := openRefreshPicker(t, reader, ws.ID, reader)
	pickerKey(t, p, tea.KeyDown) // middle Run
	pickerKey(t, p, tea.KeyTab)
	pickerKey(t, p, tea.KeyDown)
	pickerKey(t, p, tea.KeyDown) // oldest Session
	create("another client")
	pickerKey(t, p, tea.KeyCtrlR)
	requireOpens(t, p, oldest.SessionID, "")
	pickerKey(t, p, tea.KeyTab)
	requireOpens(t, p, middle.SessionID, middle.ID)
}

func TestPickerRefreshDoesNotOpenReplacementAfterPageEviction(t *testing.T) {
	ctx := context.Background()
	reader, writer := openPickerClients(t)
	// A clock tick can span several inserts on Windows. Equal timestamps
	// sort by ID, so the last insert need not be the first visible row.
	created := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	create := func() session.Session {
		s := session.New("", "same title", "learn")
		s.CreatedAt, s.UpdatedAt = created, created
		created = created.Add(time.Second)
		if err := writer.SaveSession(ctx, s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	create()
	p := openRefreshPicker(t, reader, "") // sessions-only picker
	p.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	var latest session.Session
	for i := 0; i < maxTUIPickerSessions; i++ {
		latest = create()
	}
	pickerKey(t, p, tea.KeyCtrlR)
	if !p.sessionsTruncated {
		t.Fatal("expected page eviction")
	}
	for i := 0; i < 2; i++ {
		if m := pickerKey(t, p, tea.KeyEnter); m != p {
			t.Fatal("Enter silently opened a different Session after eviction")
		}
		pickerKey(t, p, tea.KeyCtrlR) // still needs explicit selection, even after another refresh
	}
	pickerKey(t, p, tea.KeyDown)
	if !strings.Contains(p.View(), "> "+latest.ID) {
		t.Fatal("first selection is not visible in the narrow picker")
	}
	requireOpens(t, p, latest.ID, "")
}

func TestPickerRefreshEvictedRunRequiresExplicitSelection(t *testing.T) {
	ctx := context.Background()
	reader, writer := openPickerClients(t)
	ws, err := workspace.NewManager(t.TempDir(), writer).Init(ctx, "Eviction")
	if err != nil {
		t.Fatal(err)
	}
	createPickerRun(t, writer, ws.ID, "old")
	p := openRefreshPicker(t, reader, ws.ID, reader)
	var latest domain.Run
	for i := 0; i < maxTUIPickerRuns; i++ {
		latest = createPickerRun(t, writer, ws.ID, "identical")
	}
	pickerKey(t, p, tea.KeyCtrlR)
	if !p.runsTruncated || !p.sessionsTruncated {
		t.Fatal("both tabs should have evicted the original selection")
	}
	if label := p.View(); !strings.Contains(label, "select with j/k") || strings.Contains(label, "> "+latest.ID) {
		t.Fatalf("unexpected selection display: %s", label)
	}
	if m := pickerKey(t, p, tea.KeyEnter); m != p {
		t.Fatal("Enter opened an unselected Run")
	}
	pickerKey(t, p, tea.KeyTab)
	if m := pickerKey(t, p, tea.KeyEnter); m != p {
		t.Fatal("Enter opened an unselected Session")
	}
	if label := p.View(); strings.Contains(label, "> "+latest.SessionID) {
		t.Fatalf("unselected Session was highlighted: %s", label)
	}
	pickerKey(t, p, tea.KeyTab)
	pickerKey(t, p, tea.KeyUp)
	requireOpens(t, p, latest.SessionID, latest.ID)
	pickerKey(t, p, tea.KeyTab)
	if m := pickerKey(t, p, tea.KeyEnter); m != p {
		t.Fatal("reselecting a Run also selected a Session")
	}
	// A subsequent failed load cannot clear either existing truncation flag.
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	before := p.CurrentProjection()
	if err := p.Refresh(canceled); err == nil {
		t.Fatal("expected canceled store read to fail")
	}
	if !reflect.DeepEqual(before, p.CurrentProjection()) {
		t.Fatal("failed load changed truncated snapshot")
	}
}

type missionFailureStore struct {
	RunPickerStore
	failID string
}

func (s missionFailureStore) GetMission(ctx context.Context, id string) (domain.Mission, error) {
	if id == s.failID {
		return domain.Mission{}, errors.New("mission temporarily unavailable")
	}
	return s.RunPickerStore.GetMission(ctx, id)
}

func TestPickerFailedRefreshPreservesPreviousSnapshot(t *testing.T) {
	ctx := context.Background()
	reader, writer := openPickerClients(t)
	ws, err := workspace.NewManager(t.TempDir(), writer).Init(ctx, "Snapshot")
	if err != nil {
		t.Fatal(err)
	}
	create := func(goal string) domain.Run { return createPickerRun(t, writer, ws.ID, goal) }
	first := create("original")
	p := openRefreshPicker(t, reader, ws.ID, reader)
	before := p.CurrentProjection()
	// A valid new Run is processed first, then the old one's Mission read fails.
	create("newest")
	p.runStore = missionFailureStore{reader, first.MissionID}
	pickerKey(t, p, tea.KeyCtrlR)
	if !strings.Contains(p.status, "mission temporarily unavailable") {
		t.Fatalf("not reporting store failure: %s", p.status)
	}
	if got := p.CurrentProjection(); !reflect.DeepEqual(got, before) {
		t.Fatalf("partial refresh replaced previous snapshot: before=%+v after=%+v", before, got)
	}
	requireOpens(t, p, first.SessionID, first.ID)
	p.runStore = reader
	pickerKey(t, p, tea.KeyCtrlR)
	if len(p.CurrentProjection().Runs) != 2 {
		t.Fatal("new snapshot missing after recovery")
	}
	requireOpens(t, p, first.SessionID, first.ID)
}
