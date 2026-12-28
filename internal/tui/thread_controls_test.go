package tui

import (
	"context"
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

type controlsProbe struct {
	*tuiThreadProbe
	WorkspaceStore
	queue                          domain.ThreadQueuedMessagesSnapshot
	response                       domain.OperatorSteeringMessage
	err                            error
	checkFound                     bool
	writes, checks                 int
	scope                          queueScope
	key, attempt, body, withdrawID string
}

func (p *controlsProbe) ListThreadQueuedMessages(_ context.Context, thread string) (domain.ThreadQueuedMessagesSnapshot, error) {
	if thread != p.queue.ThreadID {
		return domain.ThreadQueuedMessagesSnapshot{}, errors.New("wrong thread")
	}
	return p.queue, nil
}
func (p *controlsProbe) SubmitCurrentThreadSteering(_ context.Context, t, s, r, a, b, k string) (domain.OperatorSteeringMessage, error) {
	p.writes++
	p.scope, p.key, p.attempt, p.body = queueScope{t, s, r}, k, a, b
	return p.response, p.err
}
func (p *controlsProbe) InspectCurrentThreadSteering(_ context.Context, t, s, r, a, b, k string) (domain.OperatorSteeringMessage, bool, error) {
	p.checks++
	if p.scope != (queueScope{t, s, r}) || a != p.attempt || b != p.body || k != p.key {
		panic("rebound uncertain correction")
	}
	return p.response, p.checkFound, p.err
}
func (p *controlsProbe) RetractThreadSteering(_ context.Context, t, s, r, id, k string) (domain.OperatorSteeringMessage, error) {
	p.writes++
	p.scope, p.key, p.withdrawID = queueScope{t, s, r}, k, id
	return p.response, p.err
}
func (p *controlsProbe) InspectThreadRetraction(_ context.Context, t, s, r, id, k string) (domain.OperatorSteeringMessage, bool, error) {
	p.checks++
	if p.scope != (queueScope{t, s, r}) || id != p.withdrawID || k != p.key {
		panic("rebound uncertain withdrawal")
	}
	return p.response, p.checkFound, p.err
}
func newControlsModel(t *testing.T) (*threadHarness, *controlsProbe) {
	h := newThreadHarness(t)
	p := &controlsProbe{tuiThreadProbe: h.probe}
	m := h.m
	m.workspaceStore = p
	m.turns.submitter = p
	m.turns.threadID, m.turns.scope, m.turns.liveKey = "thread-A", "old", "owner"
	m.turns.active = map[string]*threadInput{}
	m.turns.active["owner"] = &threadInput{ownerRunID: "run-old", ownerSessionID: "old"}
	m.runContext = runContext{Found: true, Run: domain.Run{ID: "run-old", SessionID: "old"}}
	m.live = activeCallView{State: "streaming", Connected: true, Info: application.ActiveCallInfo{RunID: "run-old", SessionID: "old", AttemptID: "attempt-A", ModelAttempt: 1}}
	p.queue = domain.ThreadQueuedMessagesSnapshot{ThreadID: "thread-A", RunID: "run-old", SessionID: "old"}
	m.Update(tea.WindowSizeMsg{Width: m.width, Height: m.height})
	paintViewport(t, m)
	return h, p
}
func row(id string, seq int64) domain.OperatorSteeringMessage {
	return domain.OperatorSteeringMessage{ID: id, RunID: "run-old", SessionID: "old", Sequence: seq, RequestedBy: "tui_operator", Content: "先别安装", DeliveryMode: domain.OperatorSteeringNextTurn, Status: domain.OperatorSteeringPending}
}
func dispatch(h *threadHarness, cmd tea.Cmd) {
	h.Helper()
	if cmd == nil {
		h.Fatal("expected action")
	}
	h.m.Update(cmd())
}
func TestCurrentCorrectionBindsVisibleAttemptAndNeverFallsBack(t *testing.T) {
	h, p := newControlsModel(t)
	h.write("先别安装，只跑测试")
	p.err = errors.New("no receipt")
	send := h.key(tea.KeyF2, "")
	if h.key(tea.KeyEnter, "") != nil || h.key(tea.KeyF2, "") != nil {
		t.Fatal("duplicate before receipt")
	}
	dispatch(h, send)
	if p.writes != 1 || p.attempt != "attempt-A" || p.body != h.m.input.Value() {
		t.Fatalf("scope %+v", p)
	}
	if h.key(tea.KeyEnter, "") != nil {
		t.Fatal("ambiguous F2 became next turn")
	}
	h.m.live.Info.AttemptID = "invisible-B"
	p.response = row("m", 3)
	p.response.TargetAttemptID = "attempt-A"
	p.response.DeliveryMode = domain.OperatorSteeringCurrentTurn
	p.err = nil
	dispatch(h, h.key(tea.KeyF2, ""))
	if h.m.input.Value() == "" || p.writes != 1 || p.checks != 1 {
		t.Fatal("absent lookup counted as receipt")
	}
	p.checkFound = true
	dispatch(h, h.key(tea.KeyF2, ""))
	if h.m.input.Value() != "" || p.writes != 1 || p.checks != 2 || !strings.Contains(h.m.status, "queued") {
		t.Fatal(h.m.status)
	}
	h.write("new")
	if h.key(tea.KeyF2, "") != nil || h.m.input.Value() != "new" {
		t.Fatal("new unseen call steered")
	}
}
func TestReopenedRunCorrectionResolvesOnlyThePaintedCall(t *testing.T) {
	for _, change := range []string{"none", "edit", "Session", "Run", "attempt", "model retry", "reconnect", "no Thread", "lookup failure"} {
		t.Run(change, func(t *testing.T) {
			h, p := newControlsModel(t)
			m := h.m
			m.turns = threadInputState{submitter: p}
			m.callPaint = &callPaint{}
			h.write("correct this call")
			if h.key(tea.KeyF2, "") != nil {
				t.Fatal("F2 targeted an unpainted call")
			}
			paintViewport(t, m)
			if change == "no Thread" {
				h.probe.thread = ""
			} else if change == "lookup failure" {
				h.probe.failLookup = errors.New("lookup unavailable")
			}
			lookup := h.key(tea.KeyF2, "")
			if lookup == nil || h.key(tea.KeyF2, "") != nil || h.key(tea.KeyEnter, "") != nil {
				t.Fatalf("missing or duplicate lookup: %q", m.status)
			}
			resolved := lookup()
			wantDraft := ""
			switch change {
			case "edit":
				h.write(" edited")
				wantDraft = "correct this call edited"
			case "Session":
				other := m.session
				other.ID = "other"
				m.applyActionResult(actionResult{session: other})
			case "Run":
				m.runContext.Run.ID = "other"
			case "attempt":
				m.live.Info.AttemptID = "attempt-B"
				paintViewport(t, m)
			case "model retry":
				m.live.Info.ModelAttempt++
				paintViewport(t, m)
			case "reconnect":
				m.liveGeneration++
			}
			_, send := m.Update(resolved)
			if change != "none" && change != "edit" {
				if send != nil || p.writes != 0 || m.input.Value() != "correct this call" || m.turns.threadID != "" {
					t.Fatalf("stale or missing binding sent the draft: %q", m.status)
				}
				return
			}
			p.response = row("current", 2)
			p.response.DeliveryMode, p.response.TargetAttemptID = domain.OperatorSteeringCurrentTurn, "attempt-A"
			dispatch(h, send)
			if p.writes != 1 || p.scope != (queueScope{"thread-A", "old", "run-old"}) || p.attempt != "attempt-A" ||
				p.body != "correct this call" || m.input.Value() != wantDraft {
				t.Fatalf("wrong correction target or receipt: %+v, %q", p, m.status)
			}
		})
	}
}

func TestEditedCorrectionStillChecksTheOriginalReceipt(t *testing.T) {
	h, p := newControlsModel(t)
	h.write("original correction")
	p.err = errors.New("receipt timeout")
	send := h.key(tea.KeyF2, "")
	h.write(" edited")
	dispatch(h, send)
	original := p.key
	if original == "" || !strings.Contains(h.m.status, "F2 checks") || !strings.Contains(h.m.View(), "F2 receipt") {
		t.Fatal(h.m.status)
	}
	h.write(" again")
	p.err = nil
	dispatch(h, h.key(tea.KeyF2, ""))
	if p.key != original || p.writes != 1 || p.checks != 1 {
		t.Fatalf("F2 submitted an edit instead of checking: writes=%d checks=%d", p.writes, p.checks)
	}
	p.response = row("first", 1)
	p.response.TargetAttemptID = "attempt-A"
	p.response.DeliveryMode = domain.OperatorSteeringCurrentTurn
	p.checkFound = true
	dispatch(h, h.key(tea.KeyF2, ""))
	if p.writes != 1 || p.checks != 2 || h.m.controls.current.key != "" || h.m.input.Value() != "original correction edited again" {
		t.Fatal("checking the original receipt changed or sent the edited draft")
	}
}

func TestUnconfirmedCorrectionAllowsSeparateEditedEnter(t *testing.T) {
	h, p := newControlsModel(t)
	h.write("correction")
	p.err = errors.New("receipt timeout")
	dispatch(h, h.key(tea.KeyF2, ""))
	if h.key(tea.KeyEnter, "") != nil {
		t.Fatal("unchanged correction became a new turn")
	}
	h.write(" for next turn")
	h.enter()
	next := h.send()
	if next.text != "correction for next turn" || next.key == p.key {
		t.Fatal("edited next turn reused the original correction")
	}
	next.finish <- threadReceiptMsg{submission: threadAck("thread-A", "old", "next", domain.OperatorSteeringPending)}
	h.step()
	if h.m.controls.current.key != p.key || h.m.input.Value() != "" {
		t.Fatal("next-turn receipt lost the original correction")
	}
}

func TestCurrentCorrectionRefusalEditsAndLateScope(t *testing.T) {
	h, p := newControlsModel(t)
	h.write("待办")
	for _, err := range []error{domain.ErrCurrentSteeringTargetChanged, domain.ErrCurrentSteeringNotAccepted} {
		p.err = err
		dispatch(h, h.key(tea.KeyF2, ""))
		if h.m.input.Value() != "待办" || h.m.controls.current.key != "" || !strings.Contains(h.m.status, "not sent") {
			t.Fatal(h.m.status)
		}
	}
	p.err = nil
	p.response = row("m", 1)
	p.response.TargetAttemptID = "attempt-A"
	p.response.DeliveryMode = domain.OperatorSteeringCurrentTurn
	p.response.Status = domain.OperatorSteeringCancelled
	dispatch(h, h.key(tea.KeyF2, ""))
	if h.m.input.Value() != "待办" || !strings.Contains(h.m.status, "cancelled") {
		t.Fatal("cancelled before delivery erased draft")
	}
	p.response.Status = domain.OperatorSteeringPending
	cmd := h.key(tea.KeyF2, "")
	h.write("！")
	h.key(tea.KeyBackspace, "")
	dispatch(h, cmd)
	if h.m.input.Value() != "待办" {
		t.Fatal("edited and restored draft was cleared")
	}
	cmd = h.key(tea.KeyF2, "")
	h.m.session.ID = "different"
	h.m.input.SetValue("leave me")
	dispatch(h, cmd)
	if h.m.input.Value() != "leave me" {
		t.Fatal("cross-session receipt ate draft")
	}
}
func TestQueueRetractionPinnedAndReadOnly(t *testing.T) {
	h, p := newControlsModel(t)
	h.write("draft")
	a, b, c := row("one", 1), row("two", 2), row("three", 3)
	a.Prepared = true
	b.RequestedBy = "web_operator"
	c.Content = "测试\x1b[31m"
	p.queue.Messages = []domain.QueuedOperatorSteeringMessage{{Message: a}, {Message: b}, {Message: c}}
	firstLoad := h.key(tea.KeyF3, "")
	h.key(tea.KeyEsc, "")
	dispatch(h, firstLoad)
	if h.m.controls.panel {
		t.Fatal("stale load reopened panel")
	}
	dispatch(h, h.key(tea.KeyF3, ""))
	if got := h.m.View(); !strings.Contains(got, "prepared") || !strings.Contains(got, "read-only") || strings.Contains(got, "\x1b[31m") {
		t.Fatal(got)
	}
	if h.key(tea.KeyRunes, "d") != nil {
		t.Fatal("prepared item writable")
	}
	h.key(tea.KeyDown, "")
	if h.key(tea.KeyRunes, "d") != nil {
		t.Fatal("foreign item writable")
	}
	h.key(tea.KeyDown, "")
	p.err = errors.New("connection interrupted")
	send := h.key(tea.KeyRunes, "d")
	if h.key(tea.KeyRunes, "d") != nil {
		t.Fatal("duplicate withdrawal")
	}
	dispatch(h, send)
	if p.withdrawID != "three" || p.writes != 1 || h.m.controls.uncertain == nil {
		t.Fatal(h.m.status)
	}
	p.response = c
	p.response.Status = domain.OperatorSteeringCommitted
	p.err = nil
	dispatch(h, h.key(tea.KeyRunes, "r"))
	if !strings.Contains(h.m.status, "delivered") || p.checks != 1 || p.writes != 1 {
		t.Fatal(h.m.status)
	}
	p.queue.Messages = p.queue.Messages[:2]
	dispatch(h, h.key(tea.KeyRunes, "r"))
	if h.m.controls.selected != "" || h.key(tea.KeyRunes, "d") != nil {
		t.Fatal("implicit new selection after removal")
	}
	h.key(tea.KeyEsc, "")
	if h.m.input.Value() != "draft" {
		t.Fatal("queue consumed composer draft")
	}
}
func TestSmallThreadScreenAndLiteralInput(t *testing.T) {
	h, p := newControlsModel(t)
	h.m.Update(tea.WindowSizeMsg{Width: 24, Height: 10})
	h.write("enter")
	h.write("ctrl+x")
	h.write("d")
	h.write("我是")
	if h.m.input.Value() != "enterctrl+xd我是" || p.writes != 0 {
		t.Fatal("IME/paste interpreted as command")
	}
	if s := h.m.View(); !strings.Contains(s, "Ctrl+X") || !strings.Contains(s, "F3 queue") {
		t.Fatal(s)
	}
	h.key(tea.KeyTab, "")
	if h.m.focus != focusTools || h.key(tea.KeyEnter, "") != nil {
		t.Fatal("busy Thread must allow Tab without submitting from the activity pane")
	}
	h.key(tea.KeyTab, "")
	if h.m.focus != focusInput || h.m.input.Value() != "enterctrl+xd我是" || !h.m.actionRunning() {
		t.Fatal("switching panes interrupted the Thread or changed the draft")
	}
	if h.key(tea.KeyF2, "") != nil || !strings.Contains(h.m.status, "enlarge") {
		t.Fatal(h.m.status)
	}
	dispatch(h, h.key(tea.KeyF3, ""))
	screen := h.m.View()
	lines := strings.Split(screen, "\n")
	if len(lines) > 10 {
		t.Fatal(screen)
	}
	for _, s := range lines {
		if ansi.StringWidth(s) > 24 {
			t.Fatal(s)
		}
	}
	h.key(tea.KeyEsc, "")
	h.m.Update(tea.WindowSizeMsg{Width: 18, Height: 7})
	h.m.live.Info.AttemptID = "unseen-B"
	h.m.View()
	if h.key(tea.KeyF2, "") != nil || p.writes != 0 {
		t.Fatal("hidden key dispatched")
	}
	h.m.Update(tea.WindowSizeMsg{Width: 24, Height: 10})
	h.m.View()
	dispatch(h, h.key(tea.KeyF3, ""))
	if h.key(tea.KeyCtrlX, "") != nil || h.m.controls.panel {
		t.Fatal("cancellation against hidden call")
	}
}

func TestReopenQueueDuringWithdrawalKeepsOtherMessagesVisible(t *testing.T) {
	h, p := newControlsModel(t)
	a, b := row("A", 1), row("B", 2)
	p.queue.Messages = []domain.QueuedOperatorSteeringMessage{{Message: a}, {Message: b}}
	dispatch(h, h.key(tea.KeyF3, ""))
	p.response = a
	p.response.Status = domain.OperatorSteeringCancelled
	withdraw := h.key(tea.KeyRunes, "d")
	h.key(tea.KeyEsc, "")
	if cmd := h.key(tea.KeyF3, ""); cmd != nil || !strings.Contains(h.m.View(), "#2 next queued") {
		t.Fatalf("reopening lost the pending queue: %s", h.m.View())
	}
	dispatch(h, withdraw)
	if got := h.m.View(); strings.Contains(got, "#1 next") || !strings.Contains(got, "#2 next queued") {
		t.Fatal(got)
	}
	if h.key(tea.KeyRunes, "d") != nil || p.writes != 1 {
		t.Fatal("a different message was implicitly selected")
	}
}

func TestUnconfirmedWithdrawalDoesNotHideOtherPendingMessages(t *testing.T) {
	h, p := newControlsModel(t)
	a, b := row("A", 1), row("B", 2)
	p.queue.Messages = []domain.QueuedOperatorSteeringMessage{{Message: a}, {Message: b}}
	dispatch(h, h.key(tea.KeyF3, ""))
	p.err = errors.New("timeout")
	dispatch(h, h.key(tea.KeyRunes, "d"))
	original := p.key
	if original == "" || h.m.controls.uncertain["A"].key != original || p.writes != 1 {
		t.Fatal("missing uncertain A")
	}
	h.key(tea.KeyEsc, "")
	dispatch(h, h.key(tea.KeyF3, ""))
	if !strings.Contains(h.m.View(), "#2 next queued") || !strings.Contains(h.m.View(), "withdrawal unconfirmed") {
		t.Fatal(h.m.View())
	}
	if h.key(tea.KeyRunes, "d") != nil {
		t.Fatal("retried uncertain A")
	}
	h.key(tea.KeyDown, "")
	p.response = b
	p.response.Status = domain.OperatorSteeringCancelled
	p.err = nil
	dispatch(h, h.key(tea.KeyRunes, "d"))
	if p.writes != 2 || p.withdrawID != "B" || h.m.controls.uncertain["A"].key != original {
		t.Fatal("B changed A intent")
	}
	p.withdrawID, p.key, p.response = "A", original, domain.OperatorSteeringMessage{}
	h.key(tea.KeyUp, "")
	dispatch(h, h.key(tea.KeyRunes, "r"))
	if p.checks != 1 || p.writes != 2 || h.m.controls.uncertain["A"].key != original {
		t.Fatal("check repositioned or resent A")
	}
}

func TestOutstandingReceiptChecksRotateWithoutWriting(t *testing.T) {
	h, p := newControlsModel(t)
	dispatch(h, h.key(tea.KeyF3, ""))
	c := &h.m.controls
	c.uncertain = make(map[string]withdrawResult)
	for _, id := range []string{"A", "B"} {
		c.uncertain[id] = withdrawResult{id: id, key: "key-" + id, scope: c.scope}
	}
	for _, id := range []string{"A", "B", "A"} {
		p.key, p.withdrawID, p.scope = "key-"+id, id, c.scope
		dispatch(h, h.key(tea.KeyRunes, "u"))
	}
	if p.writes != 0 || p.checks != 3 || len(c.uncertain) != 2 {
		t.Fatal("an absent receipt was treated as a result")
	}
}
