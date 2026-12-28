package httpapi

import (
	"context"
	"net/http"
	"sync"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// Only authenticated turn submissions acquire this lifetime after input validation.
type turnHostKey struct{}
type turnRequestHost struct {
	ctx    context.Context
	mu     sync.Mutex
	active sync.WaitGroup
}

func (h *turnRequestHost) admit(req context.Context) (context.Context, func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	var ctx context.Context
	var cancel context.CancelFunc
	if deadline, ok := req.Deadline(); ok {
		ctx, cancel = context.WithDeadline(context.WithoutCancel(req), deadline)
	} else {
		ctx, cancel = context.WithCancel(context.WithoutCancel(req))
	}
	if h.ctx.Err() != nil || req.Err() != nil {
		cancel()
		return ctx, func() {}
	}
	h.active.Add(1)
	stop := context.AfterFunc(h.ctx, cancel)
	return ctx, func() { stop(); cancel(); h.active.Done() }
}

// DesktopHandler binds admitted turns to the control plane, not the renderer.
// Stop it before closing the database and the tool executors.
func (a *API) DesktopHandler() (http.Handler, func()) {
	life, cancel := context.WithCancel(context.Background())
	host := &turnRequestHost{ctx: life}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), turnHostKey{}, host)))
	})
	return handler, func() { host.mu.Lock(); cancel(); host.mu.Unlock(); host.active.Wait() }
}

// Leave unrecognized surfaces bound to their original request. The immutable
// mode surface comes from the store, never from a claim made by the request.
func (a *API) ordinaryCodeTurn(ctx context.Context, threadID string) bool {
	thread, err := a.store.GetThread(ctx, threadID)
	if err != nil {
		return false
	}
	runID := thread.ActiveRunID
	if runID == "" {
		runID = thread.LastRunID
	}
	mode, err := a.store.GetRunMode(ctx, runID)
	return err == nil && mode.RunID == runID && mode.Surface == domain.ExecutionSurfaceCode
}
