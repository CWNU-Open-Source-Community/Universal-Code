// Explicit current-turn and queue controls for a bound Thread. These commands
// never send ordinary Enter, cancel a model call, or execute a new turn.
package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
)

type threadSteeringControls interface {
	SubmitCurrentThreadSteering(ctx context.Context, threadID, sessionID, runID, attemptID, content, key string) (domain.OperatorSteeringMessage, error)
	InspectCurrentThreadSteering(ctx context.Context, threadID, sessionID, runID, attemptID, content, key string) (domain.OperatorSteeringMessage, bool, error)
	RetractThreadSteering(ctx context.Context, threadID, sessionID, runID, messageID, key string) (domain.OperatorSteeringMessage, error)
	InspectThreadRetraction(ctx context.Context, threadID, sessionID, runID, messageID, key string) (domain.OperatorSteeringMessage, bool, error)
}

type queueReader interface {
	ListThreadQueuedMessages(context.Context, string) (domain.ThreadQueuedMessagesSnapshot, error)
}

type queueScope struct{ thread, session, run string }
type currentDraft struct {
	queueScope
	attempt, text, key string
}
type currentResult struct {
	req currentDraft
	msg domain.OperatorSteeringMessage
	err error
}
type currentThreadLookup struct {
	key, thread string
	generation  uint64
	target      application.ActiveCallInfo
	err         error
}
type queueListResult struct {
	stamp string
	scope queueScope
	list  domain.ThreadQueuedMessagesSnapshot
	err   error
}
type withdrawResult struct {
	key, id string
	scope   queueScope
	msg     domain.OperatorSteeringMessage
	err     error
}
type threadControlsState struct {
	current                 currentDraft
	wait, edited            bool
	panel, requireSelection bool
	// Keep uncertain withdrawals keyed by exact identity. One delayed receipt
	// cannot make unrelated entries disappear or become read-only.
	uncertain                                map[string]withdrawResult
	lastChecked                              string
	scope                                    queueScope
	listStamp, selected, withdrawing, notice string
	rows                                     []domain.OperatorSteeringMessage
}

func (m *Model) controlAdapter() threadSteeringControls {
	c, _ := m.turns.submitter.(threadSteeringControls)
	return c
}

func (m *Model) canSteerCurrent() bool {
	t, info := &m.turns, m.live.Info
	if m.live.State != "streaming" || !m.live.Connected || !m.callWasShown() || info.CancelRequested ||
		info.SessionID != m.session.ID || info.RunID == "" || info.AttemptID == "" {
		return false
	}
	if owner := t.active[t.liveKey]; owner != nil {
		return t.threadID != "" && t.scope == m.session.ID && owner.ownerSessionID == m.session.ID && owner.ownerRunID == info.RunID
	}
	return (t.scope == "" || t.scope == m.session.ID) && m.reopenedRunCall()
}

func (m *Model) steerCurrent() tea.Cmd {
	c, t, s := &m.controls, &m.turns, m.controlAdapter()
	if m.focus != focusInput || s == nil {
		return nil
	}
	if !m.steerRoom() {
		m.status = "enlarge the terminal to see the current call; no correction sent"
		return nil
	}
	if c.wait || t.pending != "" || m.pendingSteeringKey != "" {
		m.status = "waiting for message receipt"
		return nil
	}
	check := c.current.key != ""
	if !check && t.retry.key != "" {
		m.status = "next-turn receipt unconfirmed; edit the draft or use Enter to check its original submission"
		return nil
	}
	req := c.current
	if !check {
		text := m.input.Value()
		if strings.TrimSpace(text) == "" {
			m.status = "type a correction first"
			return nil
		}
		if strings.HasPrefix(strings.TrimSpace(text), "/") {
			m.status = "current-turn guidance must be text, not a slash command"
			return nil
		}
		info := m.live.Info
		if !m.canSteerCurrent() {
			m.status = "no visible current model turn; draft not sent"
			return nil
		}
		req = currentDraft{queueScope: queueScope{t.threadID, m.session.ID, info.RunID}, attempt: info.AttemptID, text: text, key: idgen.New("tui-steer")}
		c.current, c.edited = req, false
		m.status = "current-turn correction awaiting confirmation"
	} else {
		// A read-only check still belongs to the first draft, even if the
		// operator edited the composer before that receipt arrived.
		m.status = "checking current-turn correction receipt..."
	}
	c.wait = true
	if req.thread == "" {
		// A reopened Run can show a call before the first local Enter.
		// Resolve on demand without blocking input or sending from the lookup.
		submitter, target, generation := t.submitter, m.live.Info, m.liveGeneration
		return func() tea.Msg {
			ctx, cancel := context.WithTimeout(context.Background(), tuiEventPollTimeout)
			defer cancel()
			id, found, err := submitter.ResolveThreadForSession(ctx, req.session)
			if !found {
				id = ""
			}
			return currentThreadLookup{key: req.key, thread: id, generation: generation, target: target, err: err}
		}
	}
	return currentSteeringCmd(s, req, check)
}

func (m *Model) afterCurrentThreadLookup(r currentThreadLookup) tea.Cmd {
	c := &m.controls
	if !c.wait || c.current.key != r.key || c.current.session != m.session.ID {
		return nil
	}
	if r.err != nil || r.thread == "" || r.generation != m.liveGeneration || !samePaintedCall(m.live.Info, r.target) ||
		!m.canSteerCurrent() || !m.steerRoom() || c.panel || m.editDetailOpen {
		c.current, c.wait = currentDraft{}, false
		m.status = "current turn unavailable; draft not sent"
		if r.err != nil {
			m.status += ": " + singleLine(r.err.Error())
		}
		return nil
	}
	m.turns.scope, m.turns.threadID = m.session.ID, r.thread
	c.current.thread = r.thread
	return currentSteeringCmd(m.controlAdapter(), c.current, false)
}

func currentSteeringCmd(s threadSteeringControls, req currentDraft, check bool) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), tuiEventPollTimeout)
		defer cancel()
		var msg domain.OperatorSteeringMessage
		var err error
		if check {
			var found bool
			msg, found, err = s.InspectCurrentThreadSteering(ctx, req.thread, req.session, req.run, req.attempt, req.text, req.key)
			if !found {
				msg = domain.OperatorSteeringMessage{}
			}
		} else {
			msg, err = s.SubmitCurrentThreadSteering(ctx, req.thread, req.session, req.run, req.attempt, req.text, req.key)
		}
		return currentResult{req, msg, err}
	}
}

func (m *Model) finishCurrent(r currentResult) tea.Cmd {
	c := &m.controls
	if !c.wait || c.current != r.req || r.req.session != m.session.ID || r.req.thread != m.turns.threadID {
		return nil
	}
	c.wait = false
	if r.msg.ID == "" || !r.msg.Status.Valid() || r.msg.DeliveryMode != domain.OperatorSteeringCurrentTurn || r.msg.TargetAttemptID != r.req.attempt || r.msg.RunID != r.req.run || r.msg.SessionID != r.req.session {
		if errors.Is(r.err, domain.ErrCurrentSteeringTargetChanged) || errors.Is(r.err, domain.ErrCurrentSteeringNotAccepted) {
			c.current = currentDraft{}
			m.status = "current-turn correction not sent; draft retained"
		} else {
			m.status = "current-turn correction unconfirmed; F2 checks without resending"
		}
		if r.err != nil {
			m.status += ": " + singleLine(r.err.Error())
		}
		return nil
	}
	if !c.edited && r.msg.Status != domain.OperatorSteeringCancelled {
		m.input.SetValue("")
	}
	c.current = currentDraft{}
	m.status = fmt.Sprintf("current-turn correction #%d %s", r.msg.Sequence, queueState(r.msg))
	m.turns.queued = queuedReceipt{runID: r.req.run, messageID: r.msg.ID, sequence: r.msg.Sequence, status: r.msg.Status, prepared: r.msg.Prepared, notice: m.status}
	return m.threadSnapshotCmd()
}

func queueState(msg domain.OperatorSteeringMessage) string {
	switch msg.Status {
	case domain.OperatorSteeringPending:
		if msg.Prepared {
			return "prepared"
		}
		return "queued"
	case domain.OperatorSteeringCommitted:
		return "delivered"
	case domain.OperatorSteeringCancelled:
		return "cancelled"
	default:
		return "unconfirmed"
	}
}

// Same bounds as the compact TUI layout. A hidden action is never dispatched.
func (m *Model) steerRoom() bool   { return m.width >= 80 && m.height >= 24 }
func (m *Model) controlRoom() bool { return !terminalTooSmall(m.width, m.height) }

func (m *Model) loadMessageQueue() tea.Cmd {
	c := &m.controls
	s := m.turns.submitter
	reader, ok := m.workspaceStore.(queueReader)
	if s == nil || !ok || !m.controlRoom() {
		return nil
	}
	if !m.runContext.Found || m.runContext.Run.SessionID != m.session.ID {
		m.status = "no Run-backed message queue in this Session"
		return nil
	}
	if c.withdrawing != "" {
		// The receipt updates the existing rows. Keep them across Esc/F3
		// while a replacement list cannot be requested.
		c.panel = true
		return nil
	}
	if !c.panel {
		c.requireSelection = false
		c.selected = ""
		c.rows = nil
	}
	c.panel = true
	scope := queueScope{m.turns.threadID, m.session.ID, m.runContext.Run.ID}
	stamp := idgen.New("tui-queue")
	c.scope, c.listStamp, c.notice = scope, stamp, "loading queue..."
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), tuiEventPollTimeout)
		defer cancel()
		var list domain.ThreadQueuedMessagesSnapshot
		var err error
		if scope.thread == "" {
			var found bool
			scope.thread, found, err = s.ResolveThreadForSession(ctx, scope.session)
			if err == nil && !found {
				err = errors.New("no Thread for this Session")
			}
		}
		if err == nil {
			list, err = reader.ListThreadQueuedMessages(ctx, scope.thread)
		}
		return queueListResult{stamp, scope, list, err}
	}
}
func (m *Model) applyMessageQueue(r queueListResult) {
	c := &m.controls
	if !c.panel || c.listStamp != r.stamp || r.scope.session != m.session.ID || r.scope.run != m.runContext.Run.ID {
		return
	}
	c.listStamp = ""
	failure := func(reason string) { c.notice = reason; c.rows = nil; c.selected = "" }
	if r.err != nil {
		failure("queue unavailable: " + singleLine(r.err.Error()))
		return
	}
	if r.scope.thread == "" || r.list.ThreadID != r.scope.thread || r.list.SessionID != r.scope.session || r.list.RunID != r.scope.run {
		failure("no pending queue for this Run")
		return
	}
	rows := make([]domain.OperatorSteeringMessage, 0, len(r.list.Messages))
	for _, q := range r.list.Messages {
		v := q.Message
		if v.ID == "" || v.RunID != r.scope.run || v.SessionID != r.scope.session || v.Status != domain.OperatorSteeringPending {
			failure("queue binding changed; refresh")
			return
		}
		rows = append(rows, v)
	}
	hadSelection := c.selected != ""
	c.rows, c.scope, c.notice = rows, r.scope, ""
	if c.rowIndex() < 0 {
		c.selected = ""
		if !hadSelection && !c.requireSelection && len(rows) > 0 {
			c.selected = rows[0].ID
		}
		if hadSelection {
			c.requireSelection = true
			c.notice = "previous item no longer pending; select again"
		}
	}
}
func (c *threadControlsState) rowIndex() int {
	for i, v := range c.rows {
		if v.ID == c.selected {
			return i
		}
	}
	return -1
}
func (m *Model) withdrawSelected() tea.Cmd {
	c, s := &m.controls, m.controlAdapter()
	i := c.rowIndex()
	if s == nil || i < 0 || !m.controlRoom() || c.listStamp != "" || c.withdrawing != "" {
		return nil
	}
	msg := c.rows[i]
	if _, ok := c.uncertain[msg.ID]; ok {
		c.notice = "withdrawal unconfirmed; r checks this receipt"
		return nil
	}
	if len(c.uncertain) >= domain.MaxPendingOperatorSteering {
		c.notice = "too many unconfirmed withdrawals; u checks a receipt"
		return nil
	}
	scope := c.scope
	if scope.session != m.session.ID || scope.run != m.runContext.Run.ID || msg.SessionID != scope.session || msg.RunID != scope.run {
		return nil
	}
	if msg.Prepared || msg.Status != domain.OperatorSteeringPending || msg.RequestedBy != "tui_operator" {
		c.notice = "item is read-only; no withdrawal sent"
		return nil
	}
	key := idgen.New("tui-withdraw")
	c.withdrawing, c.notice = key, "withdrawal awaiting confirmation"
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), tuiEventPollTimeout)
		defer cancel()
		v, err := s.RetractThreadSteering(ctx, scope.thread, scope.session, scope.run, msg.ID, key)
		return withdrawResult{key, msg.ID, scope, v, err}
	}
}
func (m *Model) checkWithdrawal(old withdrawResult) tea.Cmd {
	c, s := &m.controls, m.controlAdapter()
	if s == nil || c.listStamp != "" || c.withdrawing != "" || old.key == "" || old.scope.session != m.session.ID || old.scope.run != m.runContext.Run.ID || old.scope.thread != c.scope.thread {
		return nil
	}
	c.withdrawing, c.notice, c.lastChecked = old.key, "checking withdrawal receipt...", old.id
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(context.Background(), tuiEventPollTimeout)
		defer cancel()
		msg, found, err := s.InspectThreadRetraction(ctx, old.scope.thread, old.scope.session, old.scope.run, old.id, old.key)
		// A missing receipt alone proves neither success nor failure. A valid
		// terminal message still tells the user what happened to the item.
		if !found && (msg.Status == domain.OperatorSteeringPending && !msg.Prepared) {
			msg = domain.OperatorSteeringMessage{}
		}
		return withdrawResult{old.key, old.id, old.scope, msg, err}
	}
}
func (m *Model) finishWithdrawal(r withdrawResult) {
	c := &m.controls
	if r.key == "" || r.key != c.withdrawing || r.scope.session != m.session.ID {
		return
	}
	c.withdrawing = ""
	v := r.msg
	if v.ID != r.id || v.RunID != r.scope.run || v.SessionID != r.scope.session || !v.Status.Valid() {
		c.notice = "withdrawal unconfirmed; r checks this receipt"
		if c.uncertain == nil {
			c.uncertain = make(map[string]withdrawResult)
		}
		c.uncertain[r.id] = withdrawResult{key: r.key, id: r.id, scope: r.scope}
	} else {
		delete(c.uncertain, r.id)
		c.notice = fmt.Sprintf("message #%d %s", v.Sequence, queueState(v))
		for i, entry := range c.rows {
			if entry.ID != v.ID {
				continue
			}
			if v.Status == domain.OperatorSteeringPending {
				c.rows[i] = v
			} else {
				c.rows = append(c.rows[:i], c.rows[i+1:]...)
				if c.selected == v.ID {
					c.requireSelection = true
					c.selected = ""
				}
			}
			break
		}
		if q := &m.turns.queued; q.runID == v.RunID && q.messageID == v.ID {
			q.status = v.Status
		}
	}
	if r.err != nil {
		c.notice += ": " + singleLine(r.err.Error())
	}
	m.status = c.notice
}
func (m *Model) panelKey(key tea.KeyMsg) tea.Cmd {
	c := &m.controls
	switch key.Type {
	case tea.KeyEsc, tea.KeyF3:
		c.panel = false
		c.listStamp = ""
		return nil
	case tea.KeyUp, tea.KeyDown:
		if len(c.rows) == 0 {
			return nil
		}
		i := c.rowIndex()
		if i < 0 {
			i = 0
		} else if key.Type == tea.KeyDown {
			i = min(i+1, len(c.rows)-1)
		} else {
			i = max(0, i-1)
		}
		c.requireSelection = false
		c.selected = c.rows[i].ID
	case tea.KeyRunes:
		if !key.Alt && !key.Paste {
			switch string(key.Runes) {
			case "r":
				if old, ok := c.uncertain[c.selected]; ok {
					return m.checkWithdrawal(old)
				}
				if c.withdrawing == "" {
					return m.loadMessageQueue()
				}
			case "u":
				// Items no longer listed may already have been consumed. Do not
				// infer what happened; inspect the original cancellation receipt.
				var first, next withdrawResult
				for _, v := range c.uncertain {
					if first.key == "" || v.id < first.id {
						first = v
					}
					if v.id > c.lastChecked && (next.key == "" || v.id < next.id) {
						next = v
					}
				}
				if next.key == "" {
					next = first
				}
				return m.checkWithdrawal(next)
			case "d":
				return m.withdrawSelected()
			}
		}
	}
	return nil
}
func (m *Model) messageQueueView() string {
	w, h := m.width, m.height
	if w <= 0 || h <= 0 {
		return ""
	}
	if !m.controlRoom() {
		return truncate("Resize | Esc back", w)
	}
	c := &m.controls
	rows := []string{"Pending message queue", "↑↓ select | d withdraw", "r refresh | Esc back"}
	if len(c.uncertain) > 0 {
		rows = append(rows, fmt.Sprintf("%d unconfirmed | u check", len(c.uncertain)))
	}
	if c.notice != "" {
		rows = append(rows, c.notice)
	}
	if len(c.rows) == 0 && c.listStamp == "" && c.notice == "" {
		rows = append(rows, "Nothing queued")
	}
	capacity := max(1, h-len(rows))
	start := max(0, c.rowIndex()-capacity+1)
	for i := start; i < len(c.rows) && len(rows) < h; i++ {
		v := c.rows[i]
		prefix := "  "
		if v.ID == c.selected {
			prefix = "> "
		}
		mode := "next"
		if v.DeliveryMode == domain.OperatorSteeringCurrentTurn {
			mode = "current"
		}
		state := queueState(v)
		if _, ok := c.uncertain[v.ID]; ok {
			state = "withdrawal unconfirmed"
		}
		if v.RequestedBy != "tui_operator" && !v.Prepared {
			state += " read-only"
		}
		text := singleLine(v.Content)
		if text == "" {
			text = fmt.Sprintf("[%d images, %d files]", v.ImageCount, v.AttachmentCount)
		}
		rows = append(rows, fmt.Sprintf("%s#%d %s %s: %s", prefix, v.Sequence, mode, state, text))
	}
	for i := range rows {
		rows[i] = truncate(rows[i], w)
	}
	return strings.Join(rows, "\n")
}

func (m *Model) controlBarVisible() bool {
	return m.controlAdapter() != nil && (m.turns.threadID != "" || m.runContext.Found)
}
func (m *Model) threadControlsHelp() string {
	if m.width < 26 {
		return "Tab  Ctrl+X  F3 queue"
	}
	if m.width < 54 {
		return "Ctrl+X cancel | F3 queue"
	}
	f2 := "F2 current"
	if m.controls.current.key != "" {
		f2 = "F2 receipt"
	}
	if !m.steerRoom() {
		return "Ctrl+X cancel | F3 queue | Enlarge for " + f2
	}
	help := "Enter next | " + f2 + " | F3 queue | Ctrl+X cancel | Tab focus"
	if label := m.visibleCallLabel(); label != "" {
		help = label + " | " + help
	}
	return truncate(help, m.width-2)
}

func (m *Model) callWasShown() bool {
	return m.callPaint.wasShown(m.live.Info) &&
		(m.live.State == "streaming" || m.live.State == "cancelling")
}
func (m *Model) visibleCallLabel() string {
	v := m.live.Info
	if v.SessionID != m.session.ID || v.AttemptID == "" || (m.live.State != "streaming" && m.live.State != "cancelling") {
		return ""
	}
	id := []rune(v.AttemptID)
	if len(id) > 10 {
		id = id[len(id)-10:]
	}
	return fmt.Sprintf("Call %s/%d", string(id), v.ModelAttempt)
}
