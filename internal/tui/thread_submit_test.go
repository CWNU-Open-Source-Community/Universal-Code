package tui

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/x/ansi"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

type tuiThreadProbe struct {
	thread     string
	failLookup error
	sends      chan tuiThreadSend
}
type tuiThreadSend struct {
	ctx                                         context.Context
	thread, sessionID, text, key, observedRunID string
	accepted                                    func(application.SubmitThreadMessageResult)
	finish                                      chan threadReceiptMsg
}

func (p *tuiThreadProbe) ResolveThreadForSession(context.Context, string) (string, bool, error) {
	return p.thread, p.thread != "", p.failLookup
}
func (p *tuiThreadProbe) SubmitThreadTurn(ctx context.Context, id, sessionID, text, key, observedRunID string, admit func(application.SubmitThreadMessageResult)) (application.ExecuteThreadTurnResult, error) {
	end := make(chan threadReceiptMsg, 1)
	p.sends <- tuiThreadSend{ctx, id, sessionID, text, key, observedRunID, admit, end}
	select {
	case r := <-end:
		return application.ExecuteThreadTurnResult{Submission: r.submission, ExecutionStarted: r.started}, r.err
	case <-ctx.Done():
		return application.ExecuteThreadTurnResult{}, ctx.Err()
	}
}

type threadHarness struct {
	*testing.T
	m      *Model
	probe  *tuiThreadProbe
	events chan tea.Msg
}

func newThreadHarness(t *testing.T) *threadHarness {
	input := textinput.New()
	input.Focus()
	p := &tuiThreadProbe{thread: "thread-A", sends: make(chan tuiThreadSend, 4)}
	m := (&Model{callPaint: &callPaint{}, input: input, session: session.Session{ID: "old"}, focus: focusInput, width: 100, height: 32}).WithThreadTurnSubmitter(p)
	return &threadHarness{t, m, p, make(chan tea.Msg, 8)}
}
func (h *threadHarness) launch(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		switch msg := cmd().(type) {
		case tea.BatchMsg:
			for _, c := range msg {
				h.launch(c)
			}
		case nil:
		default:
			h.events <- msg
		}
	}()
}
func (h *threadHarness) key(key tea.KeyType, text string) tea.Cmd {
	_, c := h.m.Update(tea.KeyMsg{Type: key, Runes: []rune(text)})
	return c
}
func (h *threadHarness) enter()         { h.launch(h.key(tea.KeyEnter, "")) }
func (h *threadHarness) write(s string) { h.key(tea.KeyRunes, s) }
func (h *threadHarness) step() {
	h.Helper()
	select {
	case msg := <-h.events:
		_, c := h.m.Update(msg)
		h.launch(c)
	case <-time.After(4 * time.Second):
		h.Fatal("no TUI event")
	}
}
func (h *threadHarness) send() tuiThreadSend {
	h.Helper()
	select {
	case call := <-h.probe.sends:
		h.Cleanup(func() {
			select {
			case call.finish <- threadReceiptMsg{}:
			default:
			}
		})
		return call
	case <-time.After(4 * time.Second):
		h.Fatal("no thread submission")
		return tuiThreadSend{}
	}
}
func threadAck(thread, sess, msg string, state domain.OperatorSteeringStatus) application.SubmitThreadMessageResult {
	return application.SubmitThreadMessageResult{Thread: domain.Thread{ID: thread, MissionID: "mission"},
		Run: domain.Run{ID: "run-" + sess, SessionID: sess, MissionID: "mission"}, Session: session.Session{ID: sess},
		Message: domain.OperatorSteeringMessage{ID: msg, RunID: "run-" + sess, SessionID: sess, Status: state, Sequence: 1}}
}

func TestThreadEnterQueuesOrStartsSuccessorWithoutLosingNewDraft(t *testing.T) {
	h := newThreadHarness(t)
	h.write("first")
	h.enter()
	h.step()
	a := h.send()
	if a.thread != "thread-A" || a.sessionID != "old" || a.text != "first" || h.m.input.Value() != "first" {
		t.Fatalf("unaligned initial send %+v", a)
	}
	if again := h.key(tea.KeyEnter, ""); again != nil {
		t.Fatal("pending Enter duplicated")
	}
	if cancel := h.key(tea.KeyCtrlX, ""); cancel != nil || h.m.cancelPending {
		t.Fatal("unconfirmed cancellation scheduled")
	}
	first := threadAck("thread-A", "old", "first-id", domain.OperatorSteeringPending)
	a.accepted(first)
	h.step()
	if h.m.input.Value() != "" || !h.m.actionRunning() {
		t.Fatal("durable owner did not release composer before completion")
	}
	h.write("test before install")
	h.enter()
	b := h.send()
	if b.key == a.key || b.thread != a.thread || b.text != "test before install" || a.observedRunID != "" || b.observedRunID != "run-old" {
		t.Fatalf("wrong follow-up dispatch %+v", b)
	}
	second := threadAck("thread-A", "successor", "second-id", domain.OperatorSteeringPending)
	h.write("!")
	h.key(tea.KeyBackspace, "")
	b.finish <- threadReceiptMsg{submission: second}
	h.step()
	if h.m.session.ID != "successor" || h.m.input.Value() != "test before install" || !strings.Contains(h.m.status, "queued") {
		t.Fatalf("follow-up %q %q %s", h.m.session.ID, h.m.input.Value(), h.m.status)
	}
	// Finishing the earlier request cannot return the view to its old Run or
	// erase text edited after the second Enter (even if its bytes match).
	first.Message.Status = domain.OperatorSteeringCommitted
	a.finish <- threadReceiptMsg{submission: first, started: true}
	h.step()
	if h.m.session.ID != "successor" || h.m.input.Value() != "test before install" || h.m.actionRunning() {
		t.Fatalf("late owner moved the current view: %+v", h.m.turns)
	}
}

func TestThreadUnknownRetryReusesIntentButEditedDraftDoesNot(t *testing.T) {
	h := newThreadHarness(t)
	h.write("once")
	h.enter()
	h.step()
	first := h.send()
	first.finish <- threadReceiptMsg{err: errors.New("no confirmation")}
	h.step()
	if h.m.input.Value() != "once" || !strings.Contains(h.m.status, "unconfirmed") {
		t.Fatal(h.m.status)
	}
	h.enter()
	retry := h.send()
	if first.key != retry.key {
		t.Fatal("ambiguous retry got a new durable key")
	}
	h.m.Update(threadReceiptMsg{key: first.key, ordinal: 1, done: true, submission: threadAck("thread-A", "old", "late", domain.OperatorSteeringCommitted)})
	if h.m.turns.pending != retry.key || h.m.input.Value() != "once" {
		t.Fatal("late attempt settled a retry")
	}
	retry.finish <- threadReceiptMsg{err: &application.ThreadMessageNotQueuedError{Cause: errors.New("rejected before enqueue")}}
	h.step()
	if !strings.Contains(h.m.status, "not sent") || h.m.input.Value() != "once" {
		t.Fatal(h.m.status)
	}
	h.enter()
	third := h.send()
	if third.key == retry.key {
		t.Fatal("a confirmed durable rejection needs a new key")
	}
	third.finish <- threadReceiptMsg{err: errors.New("unknown")}
	h.step()
	h.write("!")
	h.enter()
	fourth := h.send()
	if fourth.key == third.key || fourth.text != "once!" {
		t.Fatal("edited intent reused key")
	}
	fourth.finish <- threadReceiptMsg{submission: threadAck("thread-B", "foreign", "other", domain.OperatorSteeringPending)}
	h.step()
	if h.m.input.Value() != "once!" || h.m.session.ID != "old" {
		t.Fatal("cross-thread acknowledgement applied")
	}
}

func TestThreadAcceptedThenFailureDoesNotRestoreSentDraft(t *testing.T) {
	h := newThreadHarness(t)
	h.write("run")
	h.enter()
	h.step()
	send := h.send()
	ack := threadAck("thread-A", "old", "ack", domain.OperatorSteeringPending)
	send.accepted(ack)
	send.finish <- threadReceiptMsg{err: errors.New("provider disconnected")}
	h.step()
	h.write("new")
	h.step()
	if h.m.input.Value() != "new" || !strings.Contains(h.m.status, "accepted") || !strings.Contains(h.m.status, "provider disconnected") {
		t.Fatalf("%q %q", h.m.input.Value(), h.m.status)
	}
}

func TestThreadLookupSeparatesCommandsAndUnavailableLegacy(t *testing.T) {
	h := newThreadHarness(t)
	h.m.busy = true
	h.write("   /approve x")
	if c := h.key(tea.KeyEnter, ""); c != nil || h.m.input.Value() != "   /approve x" {
		t.Fatal("privileged command treated as text")
	}
	h.m.input.SetValue("ordinary")
	h.probe.failLookup = errors.New("database unavailable")
	h.enter()
	h.step()
	if !strings.Contains(h.m.status, "could not identify") || h.m.input.Value() != "ordinary" || len(h.probe.sends) != 0 {
		t.Fatal(h.m.status)
	}
	h.probe.failLookup = nil
	h.probe.thread = ""
	h.enter()
	h.step()
	if !strings.Contains(h.m.status, "unavailable") || h.m.input.Value() != "ordinary" {
		t.Fatal(h.m.status)
	}
}

func TestThreadQueueStatusRequiresExactDurableReceipt(t *testing.T) {
	q := queuedReceipt{runID: "run", messageID: "two", sequence: 2, status: domain.OperatorSteeringPending, notice: "message queued at sequence 2"}
	view := runContext{Found: true, Run: domain.Run{ID: "run"}, Steering: operatorSteeringContext{Messages: []operatorSteeringMetadata{{ID: "first", Sequence: 1, Status: domain.OperatorSteeringCommitted}}}}
	q.observe(view)
	if q.visibleStatus(q.notice) != q.notice {
		t.Fatal("other message consumed")
	}
	view.Run.ID = "elsewhere"
	view.Steering.Messages = []operatorSteeringMetadata{{ID: "two", Sequence: 2, Status: domain.OperatorSteeringCommitted}}
	q.observe(view)
	if q.visibleStatus(q.notice) != q.notice {
		t.Fatal("other run consumed")
	}
	view.Run.ID = "run"
	q.observe(view)
	if q.visibleStatus(q.notice) != "message at sequence 2 delivered" || q.visibleStatus("refresh failed") != "refresh failed" {
		t.Fatal("wrong queue projection")
	}
}

func TestThreadCtrlXCannotDriftToALaterOwner(t *testing.T) {
	h := newThreadHarness(t)
	h.write("one")
	h.enter()
	h.step()
	one := h.send()
	if c := h.key(tea.KeyCtrlX, ""); c != nil || one.ctx.Err() != nil {
		t.Fatal("cancellation was armed while awaiting admission")
	}
	one.accepted(threadAck("thread-A", "old", "one", domain.OperatorSteeringPending))
	h.step()
	for _, state := range []string{"discovering", "connecting"} {
		h.m.live = activeCallView{State: state}
		if c := h.key(tea.KeyCtrlX, ""); c != nil || one.ctx.Err() != nil ||
			!strings.Contains(h.m.status, "no cancellation sent") {
			t.Fatal("an owner with no visible attempt was cancelled")
		}
	}
	one.finish <- threadReceiptMsg{}
	h.step()
	h.write("two")
	h.enter()
	two := h.send()
	if two.ctx.Err() != nil {
		t.Fatal("new owner inherited cancellation")
	}
}

type threadCancelProbe struct {
	fakeActiveCallController
	request application.ActiveCallCancelRequest
}

func (p *threadCancelProbe) CancelActiveCall(_ context.Context, request application.ActiveCallCancelRequest) (application.ActiveCallCancelResult, error) {
	p.request = request
	return application.ActiveCallCancelResult{}, nil // displayed attempt has ended
}

func TestReopenedRunEnterPinsLiveRunBeforeLookup(t *testing.T) {
	h, _ := newControlsModel(t)
	m := h.m
	m.turns = threadInputState{submitter: m.turns.submitter}
	m.runContext.Run.Status = domain.RunRunning
	h.write("next step")
	lookup := h.key(tea.KeyEnter, "")
	// The cancellation reaches the UI after Enter but before the lookup.
	m.runContext.Run.Status = domain.RunCancelled
	_, submit := m.Update(lookup())
	h.launch(submit)
	follow := h.send()
	if follow.observedRunID != "run-old" || follow.sessionID != "old" {
		t.Fatalf("lost observed Run during lookup: %+v", follow)
	}
	follow.finish <- threadReceiptMsg{err: &application.ThreadMessageNotQueuedError{Cause: domain.ErrObservedThreadRunStopped}}
	h.step()
	if m.input.Value() != "next step" || !strings.Contains(m.status, "not sent") {
		t.Fatalf("stopped Run lost its draft: %q %q", m.input.Value(), m.status)
	}
	h.enter()
	explicit := h.send()
	if explicit.observedRunID != "" || explicit.key == follow.key {
		t.Fatalf("visible cancellation did not permit a fresh explicit input: %+v", explicit)
	}
	explicit.finish <- threadReceiptMsg{err: errors.New("fixture complete")}
	h.step()
}

func TestReopenedRunStoppedReceiptReleasesOnlyRejectedCall(t *testing.T) {
	for _, change := range []string{"still displayed", "another attempt", "model retry", "local owner"} {
		t.Run(change, func(t *testing.T) {
			h, _ := newControlsModel(t)
			m := h.m
			m.turns.active, m.turns.liveKey = nil, ""
			m.runContext.Run.Status = domain.RunRunning
			h.write("keep this draft")
			h.enter()
			first := h.send()
			// A stopped error alone does not prove durable rejection.
			first.finish <- threadReceiptMsg{err: domain.ErrObservedThreadRunStopped}
			h.step()
			h.enter()
			retry := h.send()
			if first.observedRunID != "run-old" || retry.key != first.key || retry.observedRunID != first.observedRunID {
				t.Fatal("unconfirmed retry changed its original intent")
			}
			// The live view can change before the durable refusal arrives.
			want := "run-old"
			switch change {
			case "still displayed":
				m.live.Info.StreamBytes++
				want = ""
			case "another attempt":
				m.live.Info.AttemptID = "attempt-B"
			case "model retry":
				m.live.Info.ModelAttempt++
			case "local owner":
				m.turns.liveKey = "new-owner"
				m.turns.active["new-owner"] = &threadInput{threadIntent: threadIntent{key: "new-owner"}, ownerRunID: "run-old", ownerSessionID: "old"}
			}
			retry.finish <- threadReceiptMsg{err: &application.ThreadMessageNotQueuedError{Cause: domain.ErrObservedThreadRunStopped}}
			h.step()
			h.enter()
			next := h.send()
			if next.observedRunID != want || next.key == retry.key || next.text != first.text {
				t.Fatalf("after stopped receipt: observation=%q want=%q text=%q", next.observedRunID, want, next.text)
			}
			next.finish <- threadReceiptMsg{err: errors.New("fixture complete")}
			h.step()
		})
	}
}

func TestReopenedRunEnterDoesNotFallBackWhenThreadIsMissing(t *testing.T) {
	h, _ := newControlsModel(t)
	h.m.turns = threadInputState{submitter: h.m.turns.submitter}
	h.probe.thread = ""
	h.write("keep this")
	lookup := h.key(tea.KeyEnter, "")
	if _, next := h.m.Update(lookup()); next != nil || h.m.busy || h.m.input.Value() != "keep this" {
		t.Fatal("reopened Run was silently redirected to ordinary Session input")
	}
}

func TestExactCancelReceiptCannotReopenTerminalCall(t *testing.T) {
	h, _ := newControlsModel(t)
	m := h.m
	m.turns.active = nil
	m.turns.liveKey = ""
	for _, state := range []string{"completed", "failed", "cancelled"} {
		m.live.State, m.cancelPending, m.status = state, true, "requesting model cancellation..."
		m.Update(activeCallCancelDoneMsg{exact: true, target: m.live.Info, generation: m.liveGeneration,
			result: application.ActiveCallCancelResult{Found: true, Call: m.live.Info, Signaled: true}})
		if m.live.State != state || m.cancelPending || strings.Contains(m.status, "requesting") {
			t.Fatalf("late cancellation overwrote %s: %+v", state, m.live)
		}
	}
}

func TestThreadCtrlXUsesDisplayedAttemptNotNewRegistryEntry(t *testing.T) {
	h := newThreadHarness(t)
	h.m.WithThreadTurnSubmitter(&controlsProbe{tuiThreadProbe: h.probe})
	h.write("first")
	h.enter()
	h.step()
	one := h.send()
	one.accepted(threadAck("thread-A", "old", "ack", domain.OperatorSteeringPending))
	h.step()
	controller := &threadCancelProbe{}
	controller.active = true
	controller.info = application.ActiveCallInfo{RunID: "run-old", SessionID: "old", AttemptID: "unseen-B", ModelAttempt: 2}
	h.m.activeCalls = controller
	h.m.live = activeCallView{State: "streaming", Info: application.ActiveCallInfo{RunID: "run-old", SessionID: "old", AttemptID: "shown-A", ModelAttempt: 1}}
	h.m.Update(tea.WindowSizeMsg{Width: 132, Height: 32})
	paintViewport(t, h.m)
	c := h.key(tea.KeyCtrlX, "")
	if c == nil {
		t.Fatal("displayed attempt had no cancel command")
	}
	h.m.Update(c())
	r := controller.request
	if r.RunID != "run-old" || r.ExpectedAttemptID != "shown-A" || r.ExpectedModelAttempt != 1 || one.ctx.Err() != nil || h.m.cancelPending {
		t.Fatalf("late cancel retargeted: %+v owner=%v pending=%v", r, one.ctx.Err(), h.m.cancelPending)
	}
	// A completed A must not make Ctrl+X cancel the foreground owner,
	// which is already draining the invisible B.
	h.m.live.State = "completed"
	if c := h.key(tea.KeyCtrlX, ""); c != nil || one.ctx.Err() != nil {
		t.Fatal("closing the first attempt cancelled its unseen successor")
	}
	old := &fakeActiveCallSubscription{events: make(chan application.ActiveCallEvent)}
	h.m.liveSubscription = old
	fresh := &fakeActiveCallSubscription{events: make(chan application.ActiveCallEvent, 1)}
	controller.subscription = fresh
	controller.info.TransportAttempt = 1
	controller.info.MaxAttempts = 1
	controller.info.Provider = "fixture"
	controller.info.Model = "fixture"
	controller.info.StartedAt = time.Now().UTC()
	fresh.events <- application.ActiveCallEvent{
		Version: application.ActiveCallEnvelopeVersion, Sequence: 1, Type: application.ActiveCallSnapshotEvent,
		Call: controller.info, CreatedAt: time.Now().UTC(),
	}
	t.Cleanup(func() { h.m.stopLiveTracking(nil) })
	_, discovery := h.m.Update(activeCallEventMsg{generation: h.m.liveGeneration, subscription: old, open: false})
	if discovery == nil {
		t.Fatal("closing the old subscription did not rediscover queued work")
	}
	h.launch(discovery)
	h.step() // subscribed, B's snapshot is still in flight
	if c := h.key(tea.KeyCtrlX, ""); c != nil || one.ctx.Err() != nil {
		t.Fatal("connecting to the next attempt cancelled the foreground owner")
	}
	h.step() // B's snapshot is ready to be shown.
	if cmd := h.key(tea.KeyCtrlX, ""); cmd != nil {
		t.Fatal("reconnect without a view authorized its successor")
	}
	paintViewport(t, h.m)
	if h.m.live.Info.AttemptID != "unseen-B" || h.m.live.State != "streaming" {
		t.Fatalf("next attempt never became visible: %+v", h.m.live)
	}
	h.m.Update(activeCallCancelDoneMsg{exact: true, target: application.ActiveCallInfo{RunID: "run-old", AttemptID: "shown-A", ModelAttempt: 1}, generation: h.m.liveGeneration, result: application.ActiveCallCancelResult{Found: true}})
	if h.m.live.Info.AttemptID != "unseen-B" {
		t.Fatal("the old cancellation response overlaid the newly visible call")
	}
	c = h.key(tea.KeyCtrlX, "")
	if c == nil {
		t.Fatal("visible next attempt had no cancellation command")
	}
	h.m.Update(c())
	if controller.request.ExpectedAttemptID != "unseen-B" || controller.request.ExpectedModelAttempt != 2 {
		t.Fatalf("cancel did not bind the now-visible attempt: %+v", controller.request)
	}
	one.finish <- threadReceiptMsg{}
	h.step()
}

func TestThreadEnterPinsDurableOwnerAndUnknownRetryKeepsItsAnchor(t *testing.T) {
	h := newThreadHarness(t)
	h.m.busy = true // e.g. a refresh; it is not evidence of a Thread owner.
	h.m.runContext = runContext{Found: true, Run: domain.Run{ID: "stale-projection"}}
	h.write("first")
	h.enter()
	h.step()
	one := h.send()
	if one.observedRunID != "" {
		t.Fatalf("anchored against a mere busy flag: %s", one.observedRunID)
	}
	accepted := threadAck("thread-A", "successor", "first", domain.OperatorSteeringPending)
	one.accepted(accepted)
	h.step()
	if h.m.runContext.Found {
		t.Fatal("expected the new Run before its projection comes back")
	}
	h.write("skip installation")
	h.enter()
	two := h.send()
	if two.observedRunID != accepted.Run.ID || two.sessionID != accepted.Session.ID || h.m.session.ID != accepted.Session.ID {
		t.Fatalf("follow-up didn't use the new durable owner: %+v", two)
	}
	one.finish <- threadReceiptMsg{submission: accepted, err: context.Canceled}
	h.step()
	two.finish <- threadReceiptMsg{err: errors.New("receipt was interrupted")}
	h.step()
	h.enter()
	retry := h.send()
	if retry.key != two.key || retry.observedRunID != two.observedRunID {
		t.Fatalf("no owner remains, but retry must preserve its first intent: %+v", retry)
	}
	retry.finish <- threadReceiptMsg{err: &application.ThreadMessageNotQueuedError{Cause: domain.ErrObservedThreadRunStopped}}
	h.step()
	h.enter()
	fresh := h.send()
	if fresh.observedRunID != "" || fresh.key == retry.key || fresh.text != two.text {
		t.Fatalf("fresh Enter should retain text but drop the rejected intent: %+v", fresh)
	}
	fresh.finish <- threadReceiptMsg{err: errors.New("fixture complete")}
	h.step()
}

func TestThreadStoppedReceiptCanReleaseAnchorBeforeOwnerFinalEvent(t *testing.T) {
	h := newThreadHarness(t)
	h.write("first")
	h.enter()
	h.step()
	owner := h.send()
	owner.accepted(threadAck("thread-A", "old", "first", domain.OperatorSteeringPending))
	h.step()
	h.write("next")
	h.enter()
	follow := h.send()
	if follow.observedRunID != "run-old" {
		t.Fatalf("missing first anchor: %+v", follow)
	}
	follow.finish <- threadReceiptMsg{err: &application.ThreadMessageNotQueuedError{Cause: domain.ErrObservedThreadRunStopped}}
	h.step()
	if !strings.Contains(h.m.status, "not sent") || h.m.input.Value() != "next" || owner.ctx.Err() != nil {
		t.Fatal("durable refusal failed to keep the draft or cancelled the existing owner")
	}
	h.enter()
	explicit := h.send()
	if explicit.observedRunID != "" || explicit.key == follow.key {
		t.Fatalf("user confirmed continuation but reused the old anchor: %+v", explicit)
	}
	explicit.finish <- threadReceiptMsg{err: errors.New("fixture complete")}
	h.step()
}

func TestThreadCtrlXDoesNotCancelNewAttemptHiddenByNarrowWindow(t *testing.T) {
	h, _ := newControlsModel(t)
	controller := &threadCancelProbe{}
	h.m.activeCalls = controller

	h.m.Update(tea.WindowSizeMsg{Width: 132, Height: 32})
	paintViewport(t, h.m)
	h.m.Update(tea.WindowSizeMsg{Width: 20, Height: 7})
	paintViewport(t, h.m)
	dispatch(h, h.key(tea.KeyCtrlX, ""))
	if controller.request.ExpectedAttemptID != "attempt-A" || controller.request.ExpectedModelAttempt != 1 {
		t.Fatalf("still-running previously displayed attempt was not the cancellation target: %+v", controller.request)
	}

	h.m.live.Info.AttemptID = "attempt-B"
	h.m.live.Info.ModelAttempt = 2
	paintViewport(t, h.m)
	if cmd := h.key(tea.KeyCtrlX, ""); cmd != nil || h.m.cancelPending || !strings.Contains(h.m.status, "no cancellation sent") {
		t.Fatalf("new attempt in a hidden view was cancellable: %q", h.m.status)
	}
	h.m.Update(tea.WindowSizeMsg{Width: 100, Height: 32})
	if cmd := h.key(tea.KeyCtrlX, ""); cmd != nil {
		t.Fatal("resizing without drawing authorized the new call")
	}
	if screen := paintViewport(t, h.m); !strings.Contains(screen, "Call attempt-B/2") {
		t.Fatalf("cancellation target not rendered: %q", screen)
	}
	dispatch(h, h.key(tea.KeyCtrlX, ""))
	if controller.request.RunID != "run-old" || controller.request.ExpectedAttemptID != "attempt-B" || controller.request.ExpectedModelAttempt != 2 {
		t.Fatalf("visible attempt did not receive its exact cancellation: %+v", controller.request)
	}
}

func TestThreadCtrlXUsesCallLabelInTrustedViewportRows(t *testing.T) {
	for _, tc := range []struct {
		width, height int
		wantCancel    bool
	}{
		{20, 7, false},
		{23, 10, false},
		{24, 9, false},
		{24, 10, true},
		{79, 32, true},
		{80, 24, true},
		{109, 24, true},
		{109, 23, true},
		{110, 23, true},
		{120, 23, true},
		{132, 23, true},
		{100, 32, true},
	} {
		t.Run(fmt.Sprintf("%dx%d", tc.width, tc.height), func(t *testing.T) {
			h, probe := newControlsModel(t)
			h.m.live.Info.AttemptID, h.m.live.Info.ModelAttempt = "attempt-B", 2
			controller := &threadCancelProbe{}
			h.m.activeCalls = controller
			const draft = "current turn correction"
			h.write(draft)
			h.m.Update(tea.WindowSizeMsg{Width: tc.width, Height: tc.height})
			checkTerminalFrame(t, h.m.Snapshot(), tc.width, tc.height)
			_ = h.m.View()
			if cmd := h.key(tea.KeyCtrlX, ""); cmd != nil {
				t.Fatal("Snapshot, unpainted View or resize authorized cancellation")
			}
			screen := paintViewport(t, h.m)
			if strings.Contains(screen, "Call attempt-B/2") != tc.wantCancel {
				t.Fatalf("unexpected call label visibility in viewport: %q", screen)
			}
			cmd := h.key(tea.KeyCtrlX, "")
			if (cmd != nil) != tc.wantCancel {
				t.Fatalf("cancel offered=%t, expected=%t (status=%q)", cmd != nil, tc.wantCancel, h.m.status)
			}
			if tc.wantCancel {
				dispatch(h, cmd)
				if controller.request.ExpectedAttemptID != "attempt-B" || controller.request.ExpectedModelAttempt != 2 {
					t.Fatalf("wrong cancellation identity: %+v", controller.request)
				}
			}
			if !tc.wantCancel {
				h.write("hidden text")
				if h.key(tea.KeyEnter, "") != nil || h.key(tea.KeyF3, "") != nil || h.m.input.Value() != draft {
					t.Fatal("hidden composer accepted input or dispatched an action")
				}
			}
			if tc.width < 80 || tc.height < 24 {
				if cmd := h.key(tea.KeyF2, ""); cmd != nil || probe.writes != 0 || h.m.input.Value() != draft {
					t.Fatal("new cancellation evidence widened the F2 control")
				}
			}
		})
	}
}

// Mirror only the standard renderer's clipping; end-to-end PTY tests exercise
// the actual Bubble Tea writer. Snapshot is intentionally side-effect free.
func paintViewport(t *testing.T, m *Model) string {
	t.Helper()
	rows := strings.Split(m.View(), "\n")
	if len(rows) > m.height {
		rows = rows[len(rows)-m.height:]
	}
	for i, row := range rows {
		rows[i] = ansi.Truncate(row, m.width, "")
	}
	var out bytes.Buffer
	if _, err := m.callPaint.write(&out, []byte(strings.Join(rows, "\n"))); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), callMarkPrefix) {
		t.Fatal("private render metadata escaped to the terminal")
	}
	return out.String()
}

func TestCallPaintRequiresCompletedWriteOfCurrentLabel(t *testing.T) {
	h, _ := newControlsModel(t)
	m := h.m
	p := m.callPaint
	m.Update(tea.WindowSizeMsg{Width: 132, Height: 32})
	oldFrame := m.View()
	m.live.Info.AttemptID = "new-attempt"
	currentFrame := m.View()
	h.write("correct only the displayed turn")
	if cmd := h.key(tea.KeyF2, ""); cmd != nil {
		t.Fatal("F2 targeted an unpainted successor")
	}
	label := m.visibleCallLabel()
	tag := p.marker(m.live.Info, label)
	for _, b := range []string{oldFrame, m.Snapshot(), label + " | " + strings.Repeat("body", 8), label[:4] + tag} {
		p.write(io.Discard, []byte(b))
		if p.wasShown(m.live.Info) {
			t.Fatal("superseded frame, untrusted text, or clipped label acknowledged a call")
		}
	}
	if _, err := p.write(shortCallWriter{}, []byte(currentFrame)); !errors.Is(err, io.ErrShortWrite) || p.wasShown(m.live.Info) {
		t.Fatal("partial write authorized cancellation")
	}
	if _, err := p.write(io.Discard, []byte(currentFrame)); err != nil || !p.wasShown(m.live.Info) {
		t.Fatal("complete frame write did not acknowledge the exact call")
	}
}

type shortCallWriter struct{}

func (shortCallWriter) Write(b []byte) (int, error) { return len(b) / 2, nil }

func TestReopenedRunSubscribesBeforePaintAndCancelsOnlyDisplayedCall(t *testing.T) {
	m, fake := newActiveCallTestModel(t)
	controller := &threadCancelProbe{fakeActiveCallController: *fake}
	m.WithActiveCallController(controller).WithThreadTurnSubmitter(&controlsProbe{})
	m.runStateStore = &midSnapshotTUIStore{}
	m.runContext = runContext{Found: true, Run: domain.Run{ID: fake.info.RunID, SessionID: m.session.ID, Status: domain.RunRunning}}
	m.callPaint = &callPaint{}
	m.Update(tea.WindowSizeMsg{Width: 132, Height: 32})
	batch, ok := m.Init()().(tea.BatchMsg)
	if !ok || len(batch) != 3 {
		t.Fatalf("expected blink, event poll and live observation on open, got %d commands", len(batch))
	}
	if !m.reopenedRunCall() || m.callWasShown() {
		t.Fatal("connecting must identify the observed Run without authorizing F2 or cancellation")
	}
	_, wait := m.Update(batch[2]())
	if wait == nil || !m.live.Connected || m.actionRunning() {
		t.Fatalf("reopened call not observed independently: %+v", m.live)
	}
	defer m.closeLiveSubscription()
	m.Update(actionDoneMsg{sourceSession: m.session.ID, result: actionResult{session: m.session, runContext: m.runContext}})
	if m.liveSubscription != fake.subscription || m.live.State != "streaming" {
		t.Fatal("refresh ended observation of the running call")
	}
	_ = m.View()
	if _, cmd := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX}); cmd != nil {
		t.Fatal("unpainted call was cancellable")
	}
	if frame := paintViewport(t, m); !strings.Contains(frame, m.visibleCallLabel()) || !m.callWasShown() {
		t.Fatal("call identity missing from the reopened Run")
	}
	controller.info.AttemptID = "unseen-successor"
	_, cancel := m.Update(tea.KeyMsg{Type: tea.KeyCtrlX})
	if cancel == nil {
		t.Fatal("painted call could not be cancelled")
	}
	m.Update(cancel())
	if controller.request.ExpectedAttemptID != fake.info.AttemptID || controller.request.ExpectedModelAttempt != fake.info.ModelAttempt {
		t.Fatalf("cancel rebound to successor: %+v", controller.request)
	}
	_, quit := m.Update(tea.KeyMsg{Type: tea.KeyEsc})
	if quit == nil {
		t.Fatal("observing another owner's call blocked exit")
	}
}

func TestReopenedRunDoesNotCancelUnseenRegistryEntry(t *testing.T) {
	h, _ := newControlsModel(t)
	h.m.turns.active = nil
	h.m.turns.threadID = ""
	controller := &threadCancelProbe{}
	controller.active, controller.info = true, h.m.live.Info
	controller.info.AttemptID = "unseen-replacement"
	h.m.activeCalls = controller
	// The observation still shows A; the registry already points to B.
	dispatch(h, h.key(tea.KeyCtrlX, ""))
	if controller.request.ExpectedAttemptID != "attempt-A" {
		t.Fatalf("reopened Run targeted unrelated registry entry: %+v", controller.request)
	}
	h.m.live.Info = controller.info
	_ = h.m.View()
	if cmd := h.key(tea.KeyCtrlX, ""); cmd != nil {
		t.Fatal("reopening conferred cancellation before paint")
	}
	paintViewport(t, h.m)
	dispatch(h, h.key(tea.KeyCtrlX, ""))
	if controller.request.ExpectedAttemptID != "unseen-replacement" {
		t.Fatal("painted replacement could not be cancelled")
	}
}

func TestRunRefreshCannotArmCancellationForTheNextCall(t *testing.T) {
	h, _ := newControlsModel(t)
	h.m.turns.active = nil
	h.m.turns.threadID = "" // Freshly opened Run: no first submission yet.
	h.m.live = activeCallView{}
	h.m.activeCalls = &threadCancelProbe{}
	if cmd := h.key(tea.KeyCtrlR, ""); cmd == nil || !h.m.busy {
		t.Fatal("refresh did not start")
	}
	if cmd := h.key(tea.KeyCtrlX, ""); cmd != nil || h.m.cancelPending {
		t.Fatal("refresh armed an asynchronous cancellation for a later call")
	}
}
