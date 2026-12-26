package tui

import (
	"context"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"strings"
	"testing"
	"time"
)

func TestLiveTrackerFollowsNextTransportAttempt(t *testing.T) {
	m, c := newActiveCallTestModel(t)
	m.busy = true
	ctx, cancel := context.WithCancel(t.Context())
	m.liveDiscoverCancel = cancel
	defer m.stopLiveTracking(nil)
	cmd := m.handleActiveCallSubscribed(m.discoverActiveCallCmd(ctx, m.liveGeneration, m.session.ID)().(activeCallSubscribedMsg))
	cmd = m.handleActiveCallEvent(cmd().(activeCallEventMsg))
	if !strings.Contains(m.live.summary(), "live=waiting-for-model") {
		t.Fatal(m.live.summary())
	}
	c.subscription.events <- application.ActiveCallEvent{Version: application.ActiveCallEnvelopeVersion, Sequence: 2, Type: application.ActiveCallFailedEvent, Call: c.info, Outcome: llm.OutcomeRateLimited, CreatedAt: time.Now().UTC()}
	cmd = m.handleActiveCallEvent(cmd().(activeCallEventMsg))
	c.subscription.Close()
	cmd = m.handleActiveCallEvent(cmd().(activeCallEventMsg))
	if cmd == nil || !strings.Contains(m.live.summary(), "live=attempt-ended") {
		t.Fatalf("first transport failure settled the active request: %s", m.live.summary())
	}
	c.info.ModelAttempt = 2
	c.info.TransportAttempt = 2
	c.subscription = &fakeActiveCallSubscription{events: make(chan application.ActiveCallEvent, 2)}
	c.subscription.events <- application.ActiveCallEvent{Version: application.ActiveCallEnvelopeVersion, Sequence: 1, Type: application.ActiveCallSnapshotEvent, Call: c.info, CreatedAt: time.Now().UTC()}
	c.subscription.events <- application.ActiveCallEvent{Version: application.ActiveCallEnvelopeVersion, Sequence: 2, Type: application.ActiveCallCompletedEvent, Call: c.info, Outcome: llm.OutcomeSuccess, CreatedAt: time.Now().UTC()}
	cmd = m.handleActiveCallSubscribed(cmd().(activeCallSubscribedMsg))
	cmd = m.handleActiveCallEvent(cmd().(activeCallEventMsg))
	m.handleActiveCallEvent(cmd().(activeCallEventMsg))
	if !strings.Contains(m.live.summary(), "live=completed") || !strings.Contains(m.live.summary(), "a=2") {
		t.Fatal(m.live.summary())
	}
}
func TestLiveTrackerClearsFailedAttemptWhenFastRetryAlreadySucceeded(t *testing.T) {
	m, c := newActiveCallTestModel(t)
	_, cancel := context.WithCancel(t.Context())
	m.liveDiscoverCancel = cancel
	m.live = activeCallView{State: "failed", Info: c.info, Outcome: llm.OutcomeRetryable}
	m.stopLiveTracking(nil)
	if m.live.summary() != "" {
		t.Fatalf("old attempt persisted: %s", m.live.summary())
	}
}
