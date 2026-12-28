package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

type hintStore struct {
	RunStateStore
	fact    domain.ThreadExecutionFacts
	err     error
	queries int
}

func (s *hintStore) GetThreadByRun(context.Context, string) (domain.Thread, error) {
	s.queries++
	return domain.Thread{ID: "thread"}, nil
}
func (s *hintStore) GetThreadExecutionFacts(context.Context, []string) (map[string]domain.ThreadExecutionFacts, error) {
	return map[string]domain.ThreadExecutionFacts{"thread": s.fact}, s.err
}

func TestSteeringHintRequiresAnIdleOrdinaryTUIQueue(t *testing.T) {
	type fixture struct {
		run    domain.Run
		mode   domain.RunModeSnapshot
		q      domain.OperatorSteeringQueueSummary
		reader hintStore
	}
	for _, tt := range []struct {
		name       string
		mutate     func(*fixture)
		want, read bool
	}{
		{"queued", func(*fixture) {}, true, true},
		{"empty", func(f *fixture) { f.q.Pending = 0 }, false, false},
		{"prepared", func(f *fixture) { f.q.Prepared = 1 }, false, false},
		{"no next", func(f *fixture) { f.q.Next = nil }, false, false},
		{"other source", func(f *fixture) { f.q.Next.RequestedBy = "cli_exec_operator" }, false, false},
		{"steer", func(f *fixture) { f.q.Next.DeliveryMode = domain.OperatorSteeringCurrentTurn }, false, false},
		{"paused", func(f *fixture) { f.run.Status = domain.RunPaused }, false, false},
		{"plan", func(f *fixture) { f.mode.Phase = domain.ExecutionPhasePlan }, false, false},
		{"other surface", func(f *fixture) { f.mode.Surface = domain.ExecutionSurfaceCyber }, false, false},
		{"approval", func(f *fixture) { f.reader.fact.PendingApproval = true }, false, true},
		{"in flight", func(f *fixture) { f.reader.fact.Unsettled = true }, false, true},
		{"unavailable", func(f *fixture) { f.reader.err = errors.New("snapshot unavailable") }, false, true},
		{"changed binding", func(f *fixture) { f.reader.fact.RunID = "successor" }, false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			const runID = "run-1"
			f := fixture{
				run:    domain.Run{ID: runID, Status: domain.RunRunning},
				mode:   domain.RunModeSnapshot{Surface: domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhaseDeliver, Profile: domain.ProfileCode},
				q:      domain.OperatorSteeringQueueSummary{RunID: runID, Pending: 1, Next: &domain.OperatorSteeringMessage{RequestedBy: "tui_operator", DeliveryMode: domain.OperatorSteeringNextTurn}},
				reader: hintStore{fact: domain.ThreadExecutionFacts{RunID: runID, RunStatus: domain.RunRunning}},
			}
			tt.mutate(&f)
			got := idleTUIQueue(context.Background(), &f.reader, f.run, f.mode, f.q)
			if got != tt.want || (f.reader.queries > 0) != tt.read {
				t.Fatalf("hint=%v, durable state reads=%d", got, f.reader.queries)
			}
		})
	}
}

func TestPendingTUIQueueFooter(t *testing.T) {
	const runID = "run-20261226190433-3f9a7f7a25f6"
	m := Model{width: 80, runContext: runContext{Found: true, Run: domain.Run{ID: runID}, Steering: operatorSteeringContext{ShowDrainHint: true, Pending: 64}}}
	want := "64 queued; CLI: universal-code run steer drain " + runID
	if got := m.contextFooter(); got != want || len(got) > m.width-2 {
		t.Fatalf("80-column footer = %q", got)
	}
	m.width = 38
	if got := m.contextFooter(); got != "64 queued; continue in CLI" {
		t.Fatalf("compact footer = %q", got)
	}
	m.width = 100
	m.runContext.Run.ID = "run-1;echo"
	if got := m.contextFooter(); !strings.HasSuffix(got, " RUN_ID") || strings.Contains(got, "echo") {
		t.Fatalf("unquoted argument: %q", got)
	}
	m.busy = true
	if got := m.contextFooter(); got != footerHelp(100) {
		t.Fatalf("busy footer = %q", got)
	}
	m.busy = false
	m.eventPollError = true
	if got := m.contextFooter(); got != footerHelp(100) {
		t.Fatalf("stale footer = %q", got)
	}
	m.eventPollError = false
	m.runContext.Steering = operatorSteeringContext{}
	if got := m.contextFooter(); got != footerHelp(100) {
		t.Fatalf("empty footer = %q", got)
	}
}

func TestPendingTUIQueueFooterAcrossResizes(t *testing.T) {
	const runID = "run-20261226190433-3f9a7f7a25f6"
	m, _ := newActiveCallTestModel(t)
	m.runContext = runContext{Found: true, Run: domain.Run{ID: runID},
		Steering: operatorSteeringContext{ShowDrainHint: true, Pending: 64}}
	m.input.SetValue("draft")
	for _, tc := range []struct {
		width int
		want  string
	}{
		{80, "64 queued; CLI: universal-code run steer drain " + runID},
		{55, "64 queued; CLI: universal-code run steer drain RUN_ID"},
		{38, "64 queued; continue in CLI"},
		{24, "64 queued; use CLI"},
	} {
		m.Update(tea.WindowSizeMsg{Width: tc.width, Height: 12})
		checkTerminalFrame(t, m.View(), tc.width, 12, "Messages", "draft", tc.want)
	}
	m.busy = true
	checkTerminalFrame(t, m.View(), 24, 12, "Tab", "Ctrl+X")
}

func TestPendingTUIQueueHintWithThreadControls(t *testing.T) {
	h, _ := newControlsModel(t)
	m := h.m
	m.runContext.Steering = operatorSteeringContext{ShowDrainHint: true, Pending: 1}
	h.write("next draft")
	live := m.live
	m.live = activeCallView{}
	// The Thread owner can be busy before discovery sees its first call.
	checkTerminalFrame(t, m.View(), m.width, m.height, "F2 current", "F3 queue", "next draft")
	delete(m.turns.active, m.turns.liveKey)
	m.turns.liveKey = ""

	// A reopened Run can also have a live call without a local owner.
	m.live = live
	checkTerminalFrame(t, m.View(), m.width, m.height, "Ctrl+X cancel", "F3 queue")
	m.live = activeCallView{}
	checkTerminalFrame(t, m.View(), m.width, m.height, "1 queued; CLI: universal-code run steer drain run-old", "next draft")
	m.Update(tea.WindowSizeMsg{Width: 24, Height: 10})
	checkTerminalFrame(t, m.View(), 24, 10, "1 queued; use CLI")
	m.eventPollError = true
	checkTerminalFrame(t, m.View(), 24, 10, "Tab", "Ctrl+X", "F3 queue")
}
