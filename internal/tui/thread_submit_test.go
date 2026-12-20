package tui

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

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
	ctx                              context.Context
	thread, text, key, observedRunID string
	accepted                         func(application.SubmitThreadMessageResult)
	finish                           chan threadReceiptMsg
}

func (p *tuiThreadProbe) ResolveThreadForSession(context.Context, string) (string, bool, error) {
	return p.thread, p.thread != "", p.failLookup
}
func (p *tuiThreadProbe) SubmitThreadTurn(ctx context.Context, id, text, key, observedRunID string, admit func(application.SubmitThreadMessageResult)) (application.ExecuteThreadTurnResult, error) {
	end := make(chan threadReceiptMsg, 1)
	p.sends <- tuiThreadSend{ctx, id, text, key, observedRunID, admit, end}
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
	m := (&Model{input: input, session: session.Session{ID: "old"}, focus: focusInput, width: 100, height: 32}).WithThreadTurnSubmitter(p)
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
	if a.thread != "thread-A" || a.text != "first" || h.m.input.Value() != "first" {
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

func TestThreadCtrlXUsesDisplayedAttemptNotNewRegistryEntry(t *testing.T) {
	h := newThreadHarness(t)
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
	h.step() // B's snapshot is now rendered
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
	if two.observedRunID != accepted.Run.ID || h.m.session.ID != accepted.Session.ID {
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
