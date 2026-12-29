package scheduler

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
)

const (
	WorkerProtocolVersion       = "scheduled-job-worker.v1"
	WorkerHealthProtocolVersion = "scheduled-job-worker-health.v1"
	WorkerConcurrency           = 1
	MinPollInterval             = 250 * time.Millisecond
	MaxPollInterval             = 60 * time.Second
	DefaultPollInterval         = 2 * time.Second
)

type DueRunner interface {
	RunDue(context.Context, string, time.Time) (bool, error)
}

type WorkerState string

const (
	WorkerReady    WorkerState = "ready"
	WorkerRunning  WorkerState = "running"
	WorkerDraining WorkerState = "draining"
	WorkerStopped  WorkerState = "stopped"
)

type WorkerHealth struct {
	ProtocolVersion    string
	State              WorkerState
	Active             bool
	PollIntervalMillis int64
	Concurrency        int
}

type WorkerConfig struct {
	PollInterval time.Duration
	OwnerID      string
	Clock        Clock
	OnError      func(error)
}

// Worker is process-local and serial. Cross-process exclusivity is enforced by
// the durable claim/fencing transaction; the single admission slot prevents overlapping
// ticks in one process.
type Worker struct {
	runner       DueRunner
	clock        Clock
	pollInterval time.Duration
	ownerID      string
	onError      func(error)
	tickSlot     chan struct{}
	healthMu     sync.RWMutex
	state        WorkerState
	active       bool
	started      bool
}

func NewWorker(runner DueRunner, config WorkerConfig) (*Worker, error) {
	if runner == nil {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"scheduled job worker runner is required")
	}
	interval := config.PollInterval
	if interval == 0 {
		interval = DefaultPollInterval
	}
	if interval < MinPollInterval || interval > MaxPollInterval {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"scheduled job worker poll interval is outside its hard bounds")
	}
	clock := config.Clock
	if clock == nil {
		clock = RealClock{}
	}
	ownerID := config.OwnerID
	if ownerID == "" {
		ownerID = idgen.New("scheduled-worker")
	}
	if ownerID != strings.TrimSpace(ownerID) || !domain.ValidAgentID(ownerID) ||
		strings.ContainsRune(ownerID, 0) {
		return nil, apperror.New(apperror.CodeInvalidArgument,
			"scheduled job worker owner identity is invalid")
	}
	return &Worker{runner: runner, clock: clock, pollInterval: interval,
		ownerID: ownerID, onError: config.OnError, state: WorkerReady, tickSlot: make(chan struct{}, 1)}, nil
}

func (w *Worker) Run(ctx context.Context) error {
	if w == nil || w.runner == nil || w.clock == nil || ctx == nil {
		return apperror.New(apperror.CodeFailedPrecondition,
			"scheduled job worker is unavailable")
	}
	w.healthMu.Lock()
	if w.started {
		w.healthMu.Unlock()
		return apperror.New(apperror.CodeFailedPrecondition,
			"scheduled job worker cannot be restarted")
	}
	w.started = true
	w.state = WorkerRunning
	w.healthMu.Unlock()
	done := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			w.healthMu.Lock()
			if w.state == WorkerRunning {
				w.state = WorkerDraining
			}
			w.healthMu.Unlock()
		case <-done:
		}
	}()
	defer func() {
		close(done)
		// A direct RunOnce may own the slot independently of the run-loop
		// context. Stop admitting new work and drain that call as well.
		w.healthMu.Lock()
		w.state = WorkerDraining
		w.healthMu.Unlock()
		w.tickSlot <- struct{}{}
		w.healthMu.Lock()
		w.state = WorkerStopped
		w.healthMu.Unlock()
		<-w.tickSlot
	}()
	timer := w.clock.NewTimer(0)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case <-timer.C():
			_, err := w.RunOnce(ctx)
			if err != nil && w.onError != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ctx.Err()) {
				w.onError(apperror.Normalize(err))
			}
			timer.Reset(w.pollInterval)
		}
	}
}

func (w *Worker) RunOnce(ctx context.Context) (bool, error) {
	if w == nil || w.runner == nil || w.clock == nil || ctx == nil {
		return false, apperror.New(apperror.CodeFailedPrecondition,
			"scheduled job worker is unavailable")
	}
	select {
	case w.tickSlot <- struct{}{}:
		defer func() { <-w.tickSlot }()
	case <-ctx.Done():
		return false, ctx.Err()
	}
	// Cancellation and a released slot can be ready simultaneously.
	if err := ctx.Err(); err != nil {
		return false, err
	}
	w.healthMu.Lock()
	if w.state == WorkerDraining || w.state == WorkerStopped {
		w.healthMu.Unlock()
		// The run-loop watcher can begin draining after the initial context
		// check. Report this caller's cancellation, not a lifecycle fault.
		if err := ctx.Err(); err != nil {
			return false, err
		}
		return false, apperror.New(apperror.CodeFailedPrecondition, "scheduled job worker is stopping or stopped")
	}
	w.active = true
	w.healthMu.Unlock()
	defer func() {
		w.healthMu.Lock()
		w.active = false
		w.healthMu.Unlock()
	}()
	return w.runner.RunDue(ctx, w.ownerID, w.clock.Now().UTC())
}

func (w *Worker) Health() WorkerHealth {
	if w == nil {
		return WorkerHealth{ProtocolVersion: WorkerHealthProtocolVersion,
			State: WorkerStopped, Concurrency: WorkerConcurrency}
	}
	w.healthMu.RLock()
	defer w.healthMu.RUnlock()
	return WorkerHealth{ProtocolVersion: WorkerHealthProtocolVersion,
		State: w.state, Active: w.active,
		PollIntervalMillis: w.pollInterval.Milliseconds(), Concurrency: WorkerConcurrency}
}
