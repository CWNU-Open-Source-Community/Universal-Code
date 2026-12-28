package tui

import (
	"context"
	"fmt"
	"regexp"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

type steeringHintStore interface {
	GetThreadByRun(context.Context, string) (domain.Thread, error)
	GetThreadExecutionFacts(context.Context, []string) (map[string]domain.ThreadExecutionFacts, error)
}

// Called on projection refresh, not on render. A quiet terminal alone does not
// mean another client isn't working on the Run or waiting for approval.
func idleTUIQueue(ctx context.Context, store RunStateStore, run domain.Run, mode domain.RunModeSnapshot, q domain.OperatorSteeringQueueSummary) bool {
	if run.Status != domain.RunRunning || mode.Surface != domain.ExecutionSurfaceCode ||
		mode.Phase != domain.ExecutionPhaseDeliver || mode.Profile != domain.ProfileCode ||
		q.Pending == 0 || q.Prepared != 0 || q.Next == nil || q.Next.RequestedBy != "tui_operator" ||
		q.Next.DeliveryMode != domain.OperatorSteeringNextTurn {
		return false
	}
	reader, ok := store.(steeringHintStore)
	if !ok {
		return false
	}
	thread, err := reader.GetThreadByRun(ctx, run.ID)
	if err != nil {
		return false
	}
	facts, err := reader.GetThreadExecutionFacts(ctx, []string{thread.ID})
	fact, ok := facts[thread.ID]
	return err == nil && ok && fact.RunID == run.ID && fact.RunStatus == domain.RunRunning &&
		!fact.PendingApproval && !fact.Unsettled && !fact.InterruptedOwner
}

// Only interpolate a shell-safe argument. Other IDs remain visible in the header.
var shellRunID = regexp.MustCompile(`^run-[A-Za-z0-9_-]+$`)

func (m *Model) contextFooter() string {
	q := m.runContext.Steering
	available := m.width - footerStyle.GetHorizontalFrameSize()
	// A local Thread turn or a live call observed on reopen can start after
	// the last durable snapshot identified the queue as idle.
	running := m.actionRunning() || m.live.Connected
	if running || m.eventPollError || !m.runContext.Found || !q.ShowDrainHint {
		if m.controlBarVisible() {
			return m.threadControlsHelp()
		}
		help := footerHelp(m.width)
		if running && m.activeCalls != nil && len(help) > available {
			return "Tab | Ctrl+X cancel"
		}
		return help
	}
	prefix := fmt.Sprintf("%d queued; CLI: universal-code run steer drain ", q.Pending)
	id := m.runContext.Run.ID
	if shellRunID.MatchString(id) && len(prefix)+len(id) <= available {
		return prefix + id
	}
	if len(prefix)+len("RUN_ID") <= available {
		return prefix + "RUN_ID"
	}
	if compact := fmt.Sprintf("%d queued; continue in CLI", q.Pending); len(compact) <= available {
		return compact
	}
	return fmt.Sprintf("%d queued; use CLI", q.Pending)
}
