package httpapi

import (
	"context"
	"fmt"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type lifetimeTurnProbe struct {
	threadTurnControllerStub
	admitted chan context.Context
	ended    chan struct{}
}

func (p *lifetimeTurnProbe) Execute(ctx context.Context, _ application.ExecuteThreadTurnRequest) (application.ExecuteThreadTurnResult, error) {
	p.admitted <- ctx
	<-ctx.Done()
	close(p.ended)
	return application.ExecuteThreadTurnResult{}, ctx.Err()
}

func TestAdmittedThreadTurnSurvivesClientDisconnectButNotHostShutdown(t *testing.T) {
	for _, name := range []string{"cli", "desktop"} {
		t.Run(name, func(t *testing.T) {
			fixture := newAPIFixture(t)
			thread, err := fixture.store.GetThreadByRun(t.Context(), fixture.run.ID)
			if err != nil {
				t.Fatal(err)
			}
			probe := &lifetimeTurnProbe{admitted: make(chan context.Context, 1), ended: make(chan struct{})}
			api, err := New(fixture.store, Config{AccessToken: testAccessToken, ControlToken: testControlToken,
				RunCreationEnabled: true, SessionMessageEnabled: true, RunLifecycleEnabled: true, RunExecutionEnabled: true,
				RunLifecycleController: application.NewRunLifecycleControlService(fixture.store), RunExecutionController: runExecutionControllerFake{}, ThreadTurnController: probe})
			if err != nil {
				t.Fatal(err)
			}
			var base string
			var stop func()
			if name == "desktop" {
				h, closeHost := api.DesktopHandler()
				server := httptest.NewServer(h)
				base = server.URL
				stop = func() { closeHost(); server.Close() }
			} else {
				server, err := NewServer(api, nil)
				if err != nil {
					t.Fatal(err)
				}
				ln, err := net.Listen("tcp", "127.0.0.1:0")
				if err != nil {
					t.Fatal(err)
				}
				life, cancel := context.WithCancel(t.Context())
				done := make(chan error, 1)
				go func() { done <- server.Serve(life, ln) }()
				base = "http://" + ln.Addr().String()
				stop = func() {
					cancel()
					if err := <-done; err != nil {
						t.Error(err)
					}
				}
			}
			stop = sync.OnceFunc(stop)
			defer stop()
			reqCtx, disconnect := context.WithCancel(t.Context())
			defer disconnect()
			req, err := http.NewRequestWithContext(reqCtx, "POST", base+ThreadCollectionPath+"/"+thread.ID+"/turns", strings.NewReader(`{"version":"thread_message_submission.v1","content":"bounded test"}`))
			if err != nil {
				t.Fatal(err)
			}
			req.Header.Set("Authorization", "Bearer "+testControlToken)
			req.Header.Set("Idempotency-Key", "admitted-facade-lifetime-test")
			req.Header.Set("Content-Type", "application/json")
			done := make(chan error, 1)
			go func() {
				r, err := http.DefaultClient.Do(req)
				if err == nil {
					b, _ := io.ReadAll(r.Body)
					r.Body.Close()
					err = fmt.Errorf("response before disconnect: %d %.200s", r.StatusCode, b)
				}
				done <- err
			}()
			var owned context.Context
			select {
			case owned = <-probe.admitted:
			case err := <-done:
				t.Fatal(err)
			case <-time.After(3 * time.Second):
				t.Fatal("not admitted")
			}
			disconnect()
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Fatal("client did not detach")
			}
			select {
			case <-owned.Done():
				t.Fatal("lost admitted turn with subscriber")
			case <-time.After(30 * time.Millisecond):
			}
			stop()
			select {
			case <-probe.ended:
			case <-time.After(3 * time.Second):
				t.Fatal("host shutdown did not stop work")
			}
		})
	}
}
func TestAdmittedTurnPreservesDeadlineAndRejectsCancelledRequest(t *testing.T) {
	host := &turnRequestHost{ctx: t.Context()}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	got, end := host.admit(ctx)
	wantDeadline, _ := ctx.Deadline()
	deadline, ok := got.Deadline()
	if !ok || deadline != wantDeadline {
		t.Error("lost explicit deadline")
	}
	cancel()
	end()
	got, end = host.admit(ctx)
	defer end()
	if got.Err() == nil {
		t.Error("admitted already-cancelled request")
	}
}

type turnSurfaceProjection struct {
	Store
	mode    domain.RunModeSnapshot
	modeErr error
}

func (s turnSurfaceProjection) GetThread(context.Context, string) (domain.Thread, error) {
	return domain.Thread{ID: "thread-test", ActiveRunID: "run-current"}, nil
}
func (s turnSurfaceProjection) GetRunMode(context.Context, string) (domain.RunModeSnapshot, error) {
	return s.mode, s.modeErr
}
func TestThreadTransportRequiresProvenCodeSurface(t *testing.T) {
	for _, tc := range []struct {
		name  string
		store turnSurfaceProjection
		want  bool
	}{
		{"code", turnSurfaceProjection{mode: domain.RunModeSnapshot{RunID: "run-current", Surface: domain.ExecutionSurfaceCode}}, true},
		{"unrecognized", turnSurfaceProjection{mode: domain.RunModeSnapshot{RunID: "run-current", Surface: domain.ExecutionSurface("another")}}, false},
		{"stale", turnSurfaceProjection{mode: domain.RunModeSnapshot{RunID: "run-other", Surface: domain.ExecutionSurfaceCode}}, false},
		{"missing", turnSurfaceProjection{modeErr: fmt.Errorf("no snapshot")}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a := API{store: tc.store}
			if got := a.ordinaryCodeTurn(t.Context(), "thread-test"); got != tc.want {
				t.Fatalf("host-owned execution %t, want %t", got, tc.want)
			}
		})
	}
}
