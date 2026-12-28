package tui

import (
	"context"
	"errors"
	"fmt"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
)

// ThreadTurnSubmitter owns ordinary product input; only a confirmed non-Thread
// session uses the traditional Session/Run paths. A lookup failure isn't one.
type ThreadTurnSubmitter interface {
	ResolveThreadForSession(context.Context, string) (threadID string, found bool, err error)
	SubmitThreadTurn(ctx context.Context, threadID, sessionID, content, operationKey, observedRunID string, onAccepted func(application.SubmitThreadMessageResult)) (application.ExecuteThreadTurnResult, error)
}

type threadInputState struct {
	submitter ThreadTurnSubmitter
	// scope tracks the visible session, which can change when the same Thread
	// creates a successor. Keys and acknowledgements never cross this scope.
	scope, threadID           string
	pending                   string
	retry                     threadIntent
	rejectedCall              application.ActiveCallInfo
	edited                    bool
	liveKey                   string
	queued                    queuedReceipt
	active                    map[string]*threadInput
	next, displayed, snapshot uint64
}

type queuedReceipt struct {
	prepared                 bool
	runID, messageID, notice string
	status                   domain.OperatorSteeringStatus
	sequence                 int64
}

// Retrying an uncertain admission reuses the whole immutable intent.
type threadIntent struct {
	key, observedRunID, observedOwnerKey string
	reopenedCall                         application.ActiveCallInfo
}

type threadInput struct {
	threadIntent
	text, sessionID            string
	ownerRunID, ownerSessionID string
	ordinal                    uint64
	wasBusy                    bool
	accepted                   bool
	cancel                     context.CancelFunc
}

type threadResolvedMsg struct {
	ordinal       uint64
	key, threadID string
	found         bool
	err           error
}

type threadReceiptMsg struct {
	ordinal       uint64
	key           string
	submission    application.SubmitThreadMessageResult
	done, started bool
	next          <-chan threadReceiptMsg
	err           error
}

type threadSnapshotMsg struct {
	sessionID string
	revision  uint64
	result    actionResult
	err       error
}

func (m *Model) WithThreadTurnSubmitter(s ThreadTurnSubmitter) *Model {
	if m != nil {
		m.turns.submitter = s
	}
	return m
}

func (m *Model) actionRunning() bool { return m.busy || len(m.turns.active) > 0 }

func (m *Model) beginThreadInput(text string) tea.Cmd {
	t := &m.turns
	if t.scope != m.session.ID {
		// Picker normally creates a fresh Model. Never reuse a previous
		// session's key, cached Thread binding, or pending projection.
		*t = threadInputState{submitter: t.submitter, scope: m.session.ID}
	}
	intent := t.retry
	if intent.key == "" {
		intent.key = idgen.New("tui-message")
		// Prefer the durable owner receipt over a possibly stale projection.
		// On reopen only a matching live call identifies in-flight input.
		if owner := t.active[t.liveKey]; owner != nil && owner.ownerSessionID == m.session.ID {
			intent.observedRunID, intent.observedOwnerKey = owner.ownerRunID, owner.key
		} else if owner == nil && m.reopenedRunCall() && !samePaintedCall(t.rejectedCall, m.live.Info) {
			intent.observedRunID, intent.reopenedCall = m.live.Info.RunID, m.live.Info
		}
		t.rejectedCall = application.ActiveCallInfo{}
	}
	key := intent.key
	t.retry, t.pending, t.edited = threadIntent{}, key, false
	t.next++
	input := &threadInput{threadIntent: intent, text: text, sessionID: m.session.ID, ordinal: t.next, wasBusy: m.busy}
	if t.active == nil {
		t.active = make(map[string]*threadInput)
	}
	t.active[key] = input
	m.status = "submitting message..."
	if t.threadID != "" {
		return m.executeThreadInput(input, t.threadID)
	}
	s := t.submitter
	return func() tea.Msg {
		id, found, err := s.ResolveThreadForSession(context.Background(), input.sessionID)
		return threadResolvedMsg{ordinal: input.ordinal, key: key, threadID: id, found: found, err: err}
	}
}

func (m *Model) afterThreadLookup(msg threadResolvedMsg) tea.Cmd {
	t := &m.turns
	input := t.active[msg.key]
	if input == nil || input.ordinal != msg.ordinal || msg.key != t.pending || t.scope != m.session.ID {
		return nil
	}
	if msg.err != nil || (msg.found && msg.threadID == "") || (!msg.found && input.observedRunID != "") {
		delete(t.active, msg.key)
		m.settleThreadDraft(input, false)
		m.status = "message not submitted: could not identify this Thread"
		if msg.err != nil {
			m.status += ": " + msg.err.Error()
		}
		return nil
	}
	if msg.found {
		t.threadID = msg.threadID
		return m.executeThreadInput(input, msg.threadID)
	}
	// Keep existing Session-only behavior. In particular, guidance entered
	// while a legacy Run was busy must never become an unrelated new turn.
	delete(t.active, msg.key)
	if input.wasBusy {
		if m.runStateStore == nil || !m.runContext.Found {
			m.settleThreadDraft(input, false)
			m.status = "operator steering queue unavailable"
			return nil
		}
		m.pendingSteeringKey, m.steeringDraftEdited = msg.key, t.edited
		t.pending, t.edited = "", false
		m.status = "queueing operator guidance..."
		return m.enqueueSteeringCmd(input.text, msg.key)
	}
	m.settleThreadDraft(input, true)
	_, cmd := m.startSubmitAction(statusForInput(input.text), input.text)
	return cmd
}

func (m *Model) executeThreadInput(input *threadInput, threadID string) tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	input.cancel = cancel
	s, key, text, ordinal, observedRunID := m.turns.submitter, input.key, input.text, input.ordinal, input.observedRunID
	sessionID := input.sessionID
	// One bounded FIFO per key: even a fast failure after admission must
	// reach the UI after the durable receipt, not race it. The executor is
	// owned by a tea.Cmd (not a background worker) and closes on all exits.
	events := make(chan threadReceiptMsg, 2)
	return tea.Batch(func() tea.Msg {
		defer close(events)
		result, err := s.SubmitThreadTurn(ctx, threadID, sessionID, text, key, observedRunID, func(r application.SubmitThreadMessageResult) {
			events <- threadReceiptMsg{ordinal: ordinal, key: key, submission: r, next: events}
		})
		events <- threadReceiptMsg{ordinal: ordinal, key: key, submission: result.Submission, done: true, started: result.ExecutionStarted, err: err}
		return nil
	}, readThreadReceipt(events))
}

func readThreadReceipt(events <-chan threadReceiptMsg) tea.Cmd {
	if events == nil {
		return nil
	}
	return func() tea.Msg {
		if event, ok := <-events; ok {
			return event
		}
		return nil
	}
}

func (m *Model) settleThreadDraft(input *threadInput, accepted bool) {
	t := &m.turns
	if input.key != t.pending {
		return
	}
	if !t.edited {
		if accepted {
			m.input.SetValue("")
		} else {
			t.retry = input.threadIntent
		}
	}
	t.pending, t.edited = "", false
}

func boundThreadReceipt(threadID string, s application.SubmitThreadMessageResult) bool {
	return threadID != "" && s.Thread.ID == threadID && s.Message.ID != "" && s.Message.Status.Valid() &&
		s.Run.ID != "" && s.Run.ID == s.Message.RunID && s.Session.ID != "" &&
		s.Session.ID == s.Run.SessionID && s.Session.ID == s.Message.SessionID &&
		s.Thread.MissionID != "" && s.Thread.MissionID == s.Run.MissionID
}

func (m *Model) afterThreadReceipt(msg threadReceiptMsg) tea.Cmd {
	t := &m.turns
	input := t.active[msg.key]
	if input == nil || input.ordinal != msg.ordinal || t.scope != m.session.ID {
		return nil
	}
	if msg.done {
		delete(t.active, msg.key)
		input.cancel()
		if t.liveKey == msg.key {
			m.stopLiveTracking(msg.err)
			t.liveKey = ""
		}
	}
	sub := msg.submission
	bound := boundThreadReceipt(t.threadID, sub)
	if !bound && !msg.done {
		return readThreadReceipt(msg.next)
	}
	if bound {
		input.accepted = true
		m.settleThreadDraft(input, true)
	} else if msg.done {
		m.settleThreadDraft(input, false)
		var rejected *application.ThreadMessageNotQueuedError
		if errors.As(msg.err, &rejected) {
			if t.retry.key == msg.key {
				t.retry = threadIntent{}
			}
			// A durable stopped result may arrive before the owner's final
			// UI event. The user can explicitly continue without its stale
			// anchor; never retire a different owner.
			if errors.Is(msg.err, domain.ErrObservedThreadRunStopped) {
				if owner := t.active[input.observedOwnerKey]; owner != nil && owner.ownerRunID == input.observedRunID {
					owner.ownerRunID = ""
				} else if input.reopenedCall.AttemptID != "" {
					// The display may still show the rejected call. Release only
					// that attempt for the next explicit Enter, without closing it.
					t.rejectedCall = input.reopenedCall
				}
			}
		}
	}
	var live tea.Cmd
	if bound && input.ordinal >= t.displayed {
		t.displayed = input.ordinal
		if sub.Session.ID != m.session.ID {
			// Drop all old-session views immediately; stale polls and snapshots
			// cannot repopulate them. Reload from the receipt's own Session.
			m.applyActionResult(actionResult{session: sub.Session})
			t.scope = sub.Session.ID
		}
		switch {
		case msg.err != nil:
			m.status = "message accepted; execution error: " + msg.err.Error()
		case sub.Message.Status == domain.OperatorSteeringCancelled:
			m.status = "message cancelled"
		case !msg.done:
			m.status = "message accepted"
		case sub.Message.Status == domain.OperatorSteeringPending:
			m.status = fmt.Sprintf("message queued at sequence %d", sub.Message.Sequence)
			t.queued = queuedReceipt{runID: sub.Run.ID, messageID: sub.Message.ID, sequence: sub.Message.Sequence, status: sub.Message.Status, prepared: sub.Message.Prepared, notice: m.status}
		case msg.started:
			m.status = "message processed"
		default:
			m.status = "message delivered"
		}
		if !msg.done {
			input.ownerRunID, input.ownerSessionID = sub.Run.ID, sub.Session.ID
			t.liveKey = msg.key
			m.cancelPending = false
		}
		if !msg.done && m.activeCalls != nil {
			if m.liveDiscoverCancel != nil {
				m.liveDiscoverCancel()
			}
			m.closeLiveSubscription()
			m.liveGeneration++
			ctx, cancel := context.WithCancel(context.Background())
			m.liveDiscoverCancel, m.actionCancel = cancel, input.cancel
			m.live = activeCallView{State: "discovering"}
			live = m.discoverActiveCallCmd(ctx, m.liveGeneration, m.session.ID)
		}
	} else if !bound && input.ordinal >= t.displayed {
		t.displayed = input.ordinal
		m.status = "message unconfirmed; draft retained"
		var rejected *application.ThreadMessageNotQueuedError
		if errors.As(msg.err, &rejected) {
			m.status = "message not sent; draft retained"
		}
		if input.accepted {
			m.status = "message accepted; execution outcome unavailable"
		}
		if msg.err != nil {
			m.status += ": " + msg.err.Error()
		}
	}
	if input.accepted {
		return tea.Batch(live, m.threadSnapshotCmd(), readThreadReceipt(msg.next))
	}
	return nil
}

func (m *Model) threadSnapshotCmd() tea.Cmd {
	if m.sessionManager == nil || m.toolManager == nil {
		return nil
	}
	t := &m.turns
	t.snapshot++
	rev, sess := t.snapshot, m.session
	return func() tea.Msg {
		res, err := m.refreshAction(context.Background(), sess, "", "")
		return threadSnapshotMsg{sessionID: sess.ID, revision: rev, result: res, err: err}
	}
}

func (m *Model) afterThreadSnapshot(msg threadSnapshotMsg) tea.Cmd {
	if msg.sessionID != m.session.ID || msg.revision != m.turns.snapshot {
		return nil
	}
	if msg.err != nil {
		m.status += "; view refresh failed: " + msg.err.Error()
		return nil
	}
	// Keep a newer event-tail snapshot if it won the race with this refresh.
	if m.runContext.Found && msg.result.runContext.Found && m.runContext.Run.ID == msg.result.runContext.Run.ID &&
		m.runContext.EventSequence > msg.result.runContext.EventSequence {
		return nil
	}
	restart := !m.runContext.Found || m.runContext.Run.Terminal()
	msg.result.status = m.status
	m.applyActionResult(msg.result)
	if restart {
		return m.scheduleRunEventPoll(tuiEventPollInterval)
	}
	return nil
}

// A queue receipt describes admission, not completion. Only upgrade it on a
// matching durable message in the same Run; absence from a bounded view, or
// completion of a different operator's turn, isn't delivery evidence.
func (q *queuedReceipt) observe(view runContext) {
	if q.status != domain.OperatorSteeringPending || !view.Found || q.runID != view.Run.ID {
		return
	}
	for _, msg := range view.Steering.Messages {
		if msg.ID == q.messageID && msg.Sequence == q.sequence {
			q.status, q.prepared = msg.Status, msg.Prepared
			return
		}
	}
}
func (q queuedReceipt) visibleStatus(status string) string {
	if q.notice == "" || q.notice != status {
		return status
	}
	switch q.status {
	case domain.OperatorSteeringPending:
		if q.prepared {
			return fmt.Sprintf("message at sequence %d prepared for delivery", q.sequence)
		}
		return status
	case domain.OperatorSteeringCommitted:
		return fmt.Sprintf("message at sequence %d delivered", q.sequence)
	case domain.OperatorSteeringCancelled:
		return fmt.Sprintf("message at sequence %d cancelled", q.sequence)
	default:
		return status
	}
}

// Never wait for an as-yet-unseen Session call on Ctrl+X: a later user's
// message may start a different call in the same Session or even the same Run.
func (m *Model) cancelVisibleThreadCall() tea.Cmd {
	if m.cancelPending {
		m.status = "model cancellation already pending"
		return nil
	}
	owner := m.turns.active[m.turns.liveKey]
	if owner == nil && m.turns.pending != "" {
		m.status = "message admission pending; no confirmed turn to cancel"
		return nil
	}
	controller := m.activeCalls
	if controller != nil {
		// For an owned turn, cancel only the call actually displayed for
		// this owner. Looking up a Session again can discover its successor.
		info := m.live.Info
		ok := owner != nil && owner.ownerSessionID == m.session.ID &&
			owner.ownerRunID != "" && owner.ownerRunID == info.RunID &&
			info.SessionID == m.session.ID && m.callPaint.wasShown(info) &&
			(m.live.State == "streaming" || m.live.State == "cancelling")
		if owner == nil && m.controlBarVisible() {
			// Reopening a Run does not make its latest registry entry visible.
			ok = m.runContext.Found && info.RunID == m.runContext.Run.ID &&
				info.SessionID == m.session.ID && m.callWasShown()
		} else if owner == nil && m.turns.threadID == "" {
			// Legacy observation, including opening a running Session, remains
			// available but must snapshot its current attempt without polling.
			info, ok = controller.ActiveCallForSession(m.session.ID)
		}
		if ok && info.SessionID == m.session.ID && info.AttemptID != "" {
			m.cancelPending = true
			m.status = "requesting model cancellation..."
			generation := m.liveGeneration
			return func() tea.Msg {
				ctx, cancel := context.WithTimeout(context.Background(), activeCallAuditTimeout)
				defer cancel()
				result, err := controller.CancelActiveCall(ctx, application.ActiveCallCancelRequest{
					RunID: info.RunID, ExpectedAttemptID: info.AttemptID, ExpectedModelAttempt: info.ModelAttempt, Reason: "cancelled from TUI",
				})
				return activeCallCancelDoneMsg{exact: true, target: info, generation: generation, result: result, err: err}
			}
		}
	}
	if owner != nil {
		// Even its first model call can complete before we learn its ID.
		// Cancelling the owner would also cancel unseen queued work.
		m.status = "waiting for a visible model call; no cancellation sent"
		return nil
	}
	m.status = "no active model call"
	return nil
}
