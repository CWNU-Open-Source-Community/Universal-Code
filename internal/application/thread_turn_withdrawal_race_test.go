package application_test

import (
	"context"
	"sync"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Return a deliberately stale pending view to the queue drain. The
// durable handoff and Supervisor must still respect the withdrawal.
type withdrawAfterQueueRead struct {
	*store.SQLiteStore
	mu            sync.Mutex
	target        string
	read, release chan struct{}
}

func (s *withdrawAfterQueueRead) GetOperatorSteering(ctx context.Context, id string) (domain.OperatorSteeringMessage, error) {
	m, err := s.SQLiteStore.GetOperatorSteering(ctx, id)
	s.mu.Lock()
	gate := id == s.target && id != "" && err == nil && m.Status == domain.OperatorSteeringPending
	if gate {
		s.target = ""
	}
	s.mu.Unlock()
	if gate {
		close(s.read)
		select {
		case <-s.release:
		case <-ctx.Done():
			return domain.OperatorSteeringMessage{}, ctx.Err()
		}
	}
	return m, err
}

func TestThreadQueueWithdrawalAfterReadDoesNotRunModel(t *testing.T) {
	provider := &gatedThreadProvider{started: make(chan struct{}), release: make(chan struct{}), lifecycleProvider: lifecycleProvider{responses: []string{
		rootActionResponse(domain.RootActionFinish, "first done", "complete", ""),
	}}}
	st, _, request := threadControlFixture(t, provider)
	gate := &withdrawAfterQueueRead{SQLiteStore: st, read: make(chan struct{}), release: make(chan struct{})}
	router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
	router.RegisterProvider(provider)
	turns := application.NewThreadTurnService(gate, application.NewRunLifecycleControlService(gate), application.NewRunExecutionHandoffService(gate, router, policy.NewDefaultChecker()))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { _, err := turns.Execute(ctx, request); done <- err }()
	awaitTurnSignal(t, provider.started)
	q := request
	q.Content = "DO_NOT_SEND_AFTER_WITHDRAWAL"
	q.OperationKey = "withdrawal-race-queued"
	accepted, err := turns.Execute(ctx, q)
	if err != nil {
		t.Fatal(err)
	}
	msg := accepted.Submission.Message
	gate.mu.Lock()
	gate.target = msg.ID
	gate.mu.Unlock()
	close(provider.release)
	awaitTurnSignal(t, gate.read)
	if _, err := application.NewSessionSteeringCancellationService(st).Cancel(ctx, application.CancelSessionSteeringRequest{
		Version: domain.SessionSteeringCancellationProtocolVersion, SessionID: msg.SessionID, MessageID: msg.ID, OperationKey: "user-withdrew-after-read", RequestedBy: request.RequestedBy, Reason: "withdraw pending item",
	}); err != nil {
		t.Fatal(err)
	}
	close(gate.release)
	if err := awaitTurnResult(t, done); err != nil {
		t.Fatal(err)
	}
	if len(provider.requests) != 1 {
		t.Fatalf("withdrawal triggered extra model call: %d", len(provider.requests))
	}
	latest, err := st.GetOperatorSteering(ctx, msg.ID)
	if err != nil || latest.Status != domain.OperatorSteeringCancelled || latest.SessionMessageID != 0 {
		t.Fatalf("withdrawal status=%v err=%v", latest, err)
	}
}
