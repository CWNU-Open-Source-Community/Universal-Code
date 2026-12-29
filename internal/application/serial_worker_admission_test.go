package application_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/scheduler"
)

type tickWorker interface {
	RunOnce(context.Context) (bool, error)
	Run(context.Context) error
}

// Keep the first real RunOnce in its handoff. Different callers have separate
// contexts, so cancelling admission cannot unblock or cancel the holder.
type admissionProbe struct {
	started, release chan struct{}
	once             sync.Once
	calls, projected atomic.Int32
}

func (p *admissionProbe) unblock() { p.once.Do(func() { close(p.release) }) }
func (p *admissionProbe) handoff() {
	if p.calls.Add(1) == 1 {
		close(p.started)
		<-p.release
	}
}
func (p *admissionProbe) RunDue(context.Context, string, time.Time) (bool, error) {
	p.handoff()
	return true, nil
}
func (p *admissionProbe) Due(context.Context, int, int) ([]domain.RunWakeIntent, error) {
	p.projected.Add(1)
	return []domain.RunWakeIntent{{RunID: "run-queued-tick"}}, nil
}
func (p *admissionProbe) Consume(context.Context, application.ConsumeRunWakeRequest) (application.ConsumeRunWakeResult, error) {
	p.handoff()
	return application.ConsumeRunWakeResult{}, nil
}

func newAdmissionWorker(t *testing.T, kind string, onError func(error)) (tickWorker, *admissionProbe, func() (string, bool)) {
	t.Helper()
	p := &admissionProbe{started: make(chan struct{}), release: make(chan struct{})}
	t.Cleanup(p.unblock)
	if kind == "scheduled" {
		w, err := scheduler.NewWorker(p, scheduler.WorkerConfig{OnError: onError})
		if err != nil {
			t.Fatal(err)
		}
		return w, p, func() (string, bool) { h := w.Health(); return string(h.State), h.Active }
	}
	w, err := application.NewRunWakeWorker(p, p, application.RunWakeWorkerConfig{OnError: onError})
	if err != nil {
		t.Fatal(err)
	}
	return w, p, func() (string, bool) { h := w.Health(); return string(h.State), h.Active }
}

func tickResult(w tickWorker, ctx context.Context) <-chan error {
	ch := make(chan error, 1)
	go func() { _, err := w.RunOnce(ctx); ch <- err }()
	return ch
}

func expectTickResult(t *testing.T, ch <-chan error, want error) {
	t.Helper()
	select {
	case err := <-ch:
		if !errors.Is(err, want) {
			t.Fatalf("RunOnce returned %v, want %v", err, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("RunOnce still waiting behind another caller, want %v", want)
	}
}

func TestSerialWorkerTickAdmission(t *testing.T) {
	for _, kind := range []string{"scheduled", "wake"} {
		t.Run(kind, func(t *testing.T) {
			w, p, _ := newAdmissionWorker(t, kind, nil)
			holder := tickResult(w, t.Context())
			<-p.started
			live := tickResult(w, t.Context())
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			expectTickResult(t, tickResult(w, ctx), context.Canceled)
			// The holder stays blocked throughout a separate waiter's deadline.
			ctx, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
			defer stop()
			expectTickResult(t, tickResult(w, ctx), context.DeadlineExceeded)
			if p.calls.Load() != 1 || kind == "wake" && p.projected.Load() != 1 {
				t.Fatal("cancelled admission performed work")
			}
			p.unblock()
			expectTickResult(t, holder, nil)
			expectTickResult(t, live, nil)
			if p.calls.Load() != 2 || kind == "wake" && p.projected.Load() != 2 {
				t.Fatal("surviving waiter was lost or duplicated")
			}
		})
	}
}

func TestSerialWorkerShutdownDrainsAlreadyAdmittedManualTick(t *testing.T) {
	for _, kind := range []string{"scheduled", "wake"} {
		t.Run(kind, func(t *testing.T) {
			w, p, health := newAdmissionWorker(t, kind, nil)
			holder := tickResult(w, t.Context())
			<-p.started
			loopCtx, cancel := context.WithCancel(t.Context())
			defer cancel()
			loop := make(chan error, 1)
			go func() { loop <- w.Run(loopCtx) }()
			waitState := func(want string) {
				t.Helper()
				deadline := time.Now().Add(2 * time.Second)
				for {
					s, a := health()
					if s == want && a {
						return
					}
					if !time.Now().Before(deadline) {
						t.Fatalf("state=%s active=%v, want %s with active handoff", s, a, want)
					}
					time.Sleep(time.Millisecond)
				}
			}
			waitState("running")
			cancel()
			waitState("draining")
			select {
			case err := <-loop:
				t.Fatalf("Run returned before active direct tick: %v", err)
			default:
			}
			p.unblock()
			expectTickResult(t, holder, nil)
			expectTickResult(t, loop, nil)
			if s, a := health(); s != "stopped" || a {
				t.Fatalf("after shutdown: state=%s active=%v", s, a)
			}
			if worked, err := w.RunOnce(t.Context()); worked || err == nil {
				t.Fatalf("stopped worker admitted another tick: worked=%v err=%v", worked, err)
			}
		})
	}
}

// Pause just after the first admission check samples a live context. The
// worker can then observe the real Run loop transition to draining before
// this goroutine resumes; no internal worker state or fake health is needed.
type sampledWorkerContext struct {
	context.Context
	once            sync.Once
	sampled, resume chan struct{}
}

func (c *sampledWorkerContext) Err() error {
	err := c.Context.Err()
	c.once.Do(func() { close(c.sampled); <-c.resume })
	return err
}

func TestSerialWorkerCancellationDuringShutdownAdmission(t *testing.T) {
	for _, kind := range []string{"scheduled", "wake"} {
		for _, caller := range []string{"Run", "RunOnce"} {
			for _, want := range []error{context.Canceled, context.DeadlineExceeded} {
				t.Run(kind+"/"+caller+"/"+want.Error(), func(t *testing.T) {
					synctest.Test(t, func(t *testing.T) {
						var logged atomic.Int32
						w, probe, health := newAdmissionWorker(t, kind, func(error) { logged.Add(1) })
						probe.unblock()
						ctx, cancel := context.WithTimeout(t.Context(), time.Second)
						defer cancel()
						gated := &sampledWorkerContext{Context: ctx, sampled: make(chan struct{}), resume: make(chan struct{})}
						loop := make(chan error, 1)
						var tick <-chan error
						if caller == "RunOnce" {
							tick = tickResult(w, gated)
							<-gated.sampled
							go func() { loop <- w.Run(ctx) }()
						} else {
							go func() { loop <- w.Run(gated) }()
							<-gated.sampled
						}
						synctest.Wait()
						if want == context.DeadlineExceeded {
							time.Sleep(time.Second) // virtual time in the synctest bubble
						} else {
							cancel()
						}
						synctest.Wait()
						state, _ := health()
						close(gated.resume)
						if tick != nil {
							expectTickResult(t, tick, want)
						}
						expectTickResult(t, loop, nil)
						if state != "draining" || logged.Load() != 0 || probe.calls.Load() != 0 || probe.projected.Load() != 0 {
							t.Fatalf("state=%s errors=%d handoffs=%d projections=%d", state, logged.Load(), probe.calls.Load(), probe.projected.Load())
						}
					})
				})
			}
		}
	}
}
