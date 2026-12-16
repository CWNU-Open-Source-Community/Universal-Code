package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type sharedTestLease struct {
	ctx      context.Context
	cancel   context.CancelFunc
	released atomic.Bool
}

func (l *sharedTestLease) Check(ctx context.Context) error {
	if e := ctx.Err(); e != nil {
		return e
	}
	return l.ctx.Err()
}
func (l *sharedTestLease) Done() <-chan struct{} { return l.ctx.Done() }
func (l *sharedTestLease) Cancel()               { l.cancel() }
func (l *sharedTestLease) Release(context.Context) error {
	l.Cancel()
	l.released.Store(true)
	return nil
}

type sharedTestWire struct {
	lease      *sharedTestLease
	messages   chan []byte
	closed     chan struct{}
	once       sync.Once
	mu         sync.Mutex
	methods    []string
	mouseTypes []string
	session    string
	url        string
	frameSize  *toolgateway.AgentBrowserViewport
}

func (w *sharedTestWire) ReadJSON(out any) error {
	select {
	case <-w.closed:
		return io.EOF
	case raw := <-w.messages:
		return json.Unmarshal(raw, out)
	}
}
func (w *sharedTestWire) WriteJSON(v any) error {
	if e := w.lease.Check(context.Background()); e != nil {
		return e
	}
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	var m struct {
		ID                int64
		SessionID, Method string
		Params            json.RawMessage
	}
	if e = json.Unmarshal(raw, &m); e != nil {
		return e
	}
	if m.SessionID != w.session {
		return errors.New("foreign native target")
	}
	w.mu.Lock()
	w.methods = append(w.methods, m.Method)
	if m.Method == "Input.dispatchMouseEvent" {
		var params struct{ Type string }
		_ = json.Unmarshal(m.Params, &params)
		w.mouseTypes = append(w.mouseTypes, params.Type)
	}
	w.mu.Unlock()
	result := any(map[string]any{})
	switch m.Method {
	case "Page.navigate":
		var params struct{ URL string }
		if err := json.Unmarshal(m.Params, &params); err != nil {
			return err
		}
		w.url = params.URL
		result = map[string]any{"frameId": "main", "loaderId": "logged-in-loader"}
		w.messages <- []byte(`{"sessionId":"native-page","method":"Page.lifecycleEvent","params":{"frameId":"main","loaderId":"logged-in-loader","name":"load"}}`)
	case "Page.getFrameTree":
		tree := map[string]any{"frame": map[string]any{"id": "main", "loaderId": "logged-in-loader", "url": w.url}}
		if browserruntime.IsWorkspacePreviewURL(w.url) {
			tree["childFrames"] = []any{map[string]any{"frame": map[string]any{"id": "child", "parentId": "main", "loaderId": "child-loader", "url": "about:srcdoc"}}}
		}
		result = map[string]any{"frameTree": tree}
	case "DOM.getDocument":
		result = map[string]any{"root": map[string]any{"backendNodeId": 1}}
	case "Page.getLayoutMetrics":
		result = map[string]any{"cssLayoutViewport": map[string]any{"clientWidth": 800, "clientHeight": 600}}
	case "Page.createIsolatedWorld":
		var params struct{ FrameID string }
		_ = json.Unmarshal(m.Params, &params)
		world := 1
		if params.FrameID == "child" {
			world = 2
		}
		result = map[string]any{"executionContextId": world}
	case "DOM.resolveNode":
		result = map[string]any{"object": map[string]any{"objectId": "document"}}
	case "Runtime.callFunctionOn":
		var params struct {
			FunctionDeclaration string
			ExecutionContextID  int
		}
		_ = json.Unmarshal(m.Params, &params)
		outer := toolgateway.AgentBrowserViewport{Width: 800, Height: 600}
		size := outer
		if w.frameSize != nil {
			size = *w.frameSize
		}
		if strings.Contains(params.FunctionDeclaration, "dataset.preview") {
			scale := min(1, 800/float64(size.Width), 600/float64(size.Height))
			width, height := scale*float64(size.Width), scale*float64(size.Height)
			result = map[string]any{"result": map[string]any{"value": map[string]any{
				"outer": outer, "viewport": size, "rect": browserruntime.AgentBrowserRect{X: (800 - width) / 2, Y: (600 - height) / 2, Width: width, Height: height},
			}}}
			break
		}
		if params.FunctionDeclaration == `function(){return {width:innerWidth,height:innerHeight}}` {
			if params.ExecutionContextID != 2 {
				size = outer
			}
			result = map[string]any{"result": map[string]any{"value": size}}
			break
		}
		result = map[string]any{"result": map[string]any{"value": map[string]any{"title": "Signed-in account", "text": "Existing signed-in page", "ready": "complete", "layout": map[string]any{"viewport": map[string]int{"width": 800, "height": 600}}}}}
	case "Accessibility.getFullAXTree":
		result = map[string]any{"nodes": []any{}}
	}
	reply, _ := json.Marshal(map[string]any{"id": m.ID, "sessionId": m.SessionID, "result": result})
	select {
	case w.messages <- reply:
		return nil
	case <-w.closed:
		return io.EOF
	}
}
func (w *sharedTestWire) SetWriteDeadline(time.Time) error { return nil }
func (w *sharedTestWire) Close() error                     { w.once.Do(func() { close(w.closed) }); return nil }
func (w *sharedTestWire) called(name string) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, m := range w.methods {
		if m == name {
			return true
		}
	}
	return false
}

func sharedBrowserTestProvider(t *testing.T, s *AgentBrowserService) (*atomic.Int32, *[]*sharedTestWire) {
	t.Helper()
	calls := &atomic.Int32{}
	wires := &[]*sharedTestWire{}
	s.options.SharedPage = func(_ context.Context, request browserruntime.AgentBrowserStartRequest) (browserruntime.AgentBrowserAttachedPage, error) {
		calls.Add(1)
		ctx, cancel := context.WithCancel(context.Background())
		lease := &sharedTestLease{ctx: ctx, cancel: cancel}
		wire := &sharedTestWire{lease: lease, messages: make(chan []byte, 128), closed: make(chan struct{}), session: "native-page", url: "https://example.org/account"}
		*wires = append(*wires, wire)
		if request.Authority.RunID == "" {
			t.Fatal("missing bound Run")
		}
		return browserruntime.AgentBrowserAttachedPage{PageID: "native-page", SessionID: wire.session, Connection: wire, Lease: lease, InstallNetworkPolicy: func(context.Context, browserruntime.AgentBrowserAttachedNetworkPolicy) error { return nil }}, nil
	}
	return calls, wires
}

const sharedTestPreviewURL = "http://127.0.0.1:8181" + browserruntime.WorkspacePreviewPathPrefix + "ABCDEFGHIJKLMNOPQRSTUVWXYZ"

func TestSharedBrowserStatusAndWorkspacePreviewUseRequestedInnerViewport(t *testing.T) {
	service, st, _, supervisor, turn := newAgentBrowserFixture(t)
	calls, wires := sharedBrowserTestProvider(t, service)
	const target = sharedTestPreviewURL
	var resolutions int
	var previewCtx context.Context
	service.options.ResolveWorkspacePreview = func(ctx context.Context, a toolgateway.AgentBrowserCallAuthority, path string, size *toolgateway.AgentBrowserViewport) (string, error) {
		if size == nil || size.Width != 1440 || size.Height != 950 {
			t.Fatalf("missing shared preview viewport: %+v", size)
		}
		(*wires)[0].frameSize = size
		resolutions++
		previewCtx = ctx
		if err := service.CheckWorkspacePreview(ctx, a); err != nil {
			t.Fatalf("recheck failed for active preview: %v", err)
		}
		if ctx.Err() != nil || a.Role != domain.AgentRoleRoot || a.RunID != turn.Run.ID || a.WorkspaceID != st.workspace.ID || path != "out/report.svg" {
			t.Fatalf("unexpected preview authority or path: %+v %q", a, path)
		}
		return target, nil
	}
	checkStatus := func(cold bool) AgentBrowserView {
		t.Helper()
		call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserStatusTool, `{"version":"browser_status.v2"}`)
		waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call)
		var result supervisorToolResultEnvelope
		var view AgentBrowserView
		if err != nil || waiting || json.Unmarshal([]byte(st.calls[call.CallID].ResultJSON), &result) != nil || json.Unmarshal([]byte(result.Stdout), &view) != nil {
			t.Fatalf("browser_status returned no evidence: %+v %v", st.calls[call.CallID], err)
		}
		c := view.Capabilities
		if !c.Available || c.CanStart != cold || !c.WorkspacePreview || c.ProtocolVersion != toolgateway.AgentBrowserAuthorityVersion ||
			c.ViewportMode != browserruntime.AgentBrowserSharedViewport || len(c.SupportedActions) != 10 || view.Headless {
			t.Fatalf("invalid shared browser capabilities: %+v", view)
		}
		return view
	}
	before := checkStatus(true)
	if calls.Load() != 0 || resolutions != 0 {
		t.Fatal("status started a page or preview")
	}
	call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserNavigateTool, `{"version":"browser_navigate.v2","workspace_path":"out/report.svg","viewport":{"width":1440,"height":950}}`)
	waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call)
	receipt := st.calls[call.CallID]
	if previewCtx == nil || !errors.Is(previewCtx.Err(), context.Canceled) {
		t.Fatal("preview endpoint context outlived navigation")
	}
	if err != nil || waiting || receipt.Status != domain.SupervisorToolCompleted || calls.Load() != 1 || resolutions != 1 || receipt.PayloadJSON != call.PayloadJSON {
		t.Fatalf("preview did not settle with its exact durable intent: %+v err=%v", receipt, err)
	}
	var result supervisorToolResultEnvelope
	var nav browserruntime.AgentBrowserNavigation
	if json.Unmarshal([]byte(receipt.ResultJSON), &result) != nil || json.Unmarshal([]byte(result.Stdout), &nav) != nil ||
		nav.CanonicalURL != target || nav.Viewport == nil || *nav.Viewport != (browserruntime.AgentBrowserViewport{Width: 1440, Height: 950}) ||
		nav.ViewportMode != browserruntime.AgentBrowserPreviewViewport || nav.SessionID != before.SessionID {
		t.Fatalf("expected host URL and actual viewport: %+v", receipt)
	}
	after := checkStatus(false)
	if after.SessionID != before.SessionID || after.CanonicalURL != target || after.DocumentEpoch != nav.DocumentEpoch {
		t.Fatalf("status projected another page: %+v", after)
	}
	wire := (*wires)[0]
	if !wire.called("Page.navigate") || wire.called("Emulation.setDeviceMetricsOverride") || wire.called("Target.createTarget") {
		t.Fatal("preview failed to use the existing unmodified page")
	}
	st.calls[call.CallID] = call
	if _, err := runAgentBrowserFixtureCall(t, supervisor, turn, call); err != nil || resolutions != 1 || st.calls[call.CallID].ErrorCode != "outcome_unknown" {
		t.Fatalf("replayed local preview: %+v %v", st.calls[call.CallID], err)
	}
}

func TestSharedBrowserRejectsPreviewURLReplayBeforeServiceCheckOrNavigation(t *testing.T) {
	service, st, _, supervisor, turn := newAgentBrowserFixture(t)
	calls, wires := sharedBrowserTestProvider(t, service)
	service.options.ServiceReadiness = browserReadinessTest{ready: true}
	service.options.ResolveWorkspacePreview = func(_ context.Context, _ toolgateway.AgentBrowserCallAuthority, name string, size *toolgateway.AgentBrowserViewport) (string, error) {
		if size != nil {
			t.Fatal("implicit viewport was turned into a fixed preview")
		}
		if name != "index.html" {
			t.Fatalf("unexpected preview path: %s", name)
		}
		return sharedTestPreviewURL, nil
	}
	run := func(name toolgateway.ToolName, payload string) domain.SupervisorToolCall {
		t.Helper()
		call := agentBrowserFixtureCall(t, service, st, name, payload)
		if waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call); err != nil || waiting {
			t.Fatalf("unexpected dispatch error: %v waiting=%t", err, waiting)
		}
		return st.calls[call.CallID]
	}
	replay := func(target, jobID string) {
		t.Helper()
		payload, _ := json.Marshal(toolgateway.AgentBrowserPayload{Version: "browser_navigate.v2", URL: target, ServiceJobID: jobID})
		result := run(toolgateway.BrowserNavigateTool, string(payload))
		if result.Status != domain.SupervisorToolFailed || !strings.Contains(result.ResultJSON, "browser_preview_url_expired") ||
			!strings.Contains(result.ResultJSON, "workspace_path") || strings.Contains(result.ResultJSON, target) {
			t.Fatalf("unsafe or misleading replay receipt: %+v", result)
		}
	}
	// A previous browser session can leave a one-use address in model history.
	const old = "http://127.0.0.1:8180" + browserruntime.WorkspacePreviewPathPrefix + "22222222222222222222222222"
	replay(old, turn.Run.ID)
	if status := run(toolgateway.BrowserStatusTool, `{"version":"browser_status.v2"}`); status.Status != domain.SupervisorToolCompleted {
		t.Fatalf("lost status after rejected preview service: %+v", status)
	}
	replay(old, "")
	if calls.Load() != 0 {
		t.Fatal("replay attached a native page")
	}
	preview := run(toolgateway.BrowserNavigateTool, `{"version":"browser_navigate.v2","workspace_path":"index.html"}`)
	if preview.Status != domain.SupervisorToolCompleted || !strings.Contains(preview.ResultJSON, sharedTestPreviewURL) || calls.Load() != 1 {
		t.Fatalf("fresh workspace preview failed: %+v", preview)
	}
	wire := (*wires)[0]
	before, err := service.GetStatus(t.Context(), turn.Run.ID)
	if err != nil {
		t.Fatal(err)
	}
	replay(sharedTestPreviewURL, "")
	after, err := service.GetStatus(t.Context(), turn.Run.ID)
	if err != nil || before.SessionID != after.SessionID || before.DocumentEpoch != after.DocumentEpoch ||
		after.CanonicalURL != sharedTestPreviewURL || wire.lease.released.Load() {
		t.Fatalf("replay replaced the current page: %+v err=%v", after, err)
	}
	ordinary := run(toolgateway.BrowserNavigateTool, `{"version":"browser_navigate.v2","url":"http://127.0.0.1:8181/report"}`)
	if ordinary.Status != domain.SupervisorToolCompleted || wire.url != "http://127.0.0.1:8181/report" || calls.Load() != 1 {
		t.Fatalf("ordinary navigation was blocked or launched a second browser: %+v", ordinary)
	}
}

func TestSharedBrowserFirstAuthorizedSnapshotAttachesLoggedInPage(t *testing.T) {
	service, st, _, supervisor, turn := newAgentBrowserFixture(t)
	calls, wires := sharedBrowserTestProvider(t, service)
	service.launch = func(context.Context, browserruntime.AgentBrowserStartRequest) (agentBrowserRuntime, error) {
		t.Error("opened shadow browser")
		return nil, errors.New("must attach exact page")
	}
	call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserSnapshotTool, `{"version":"browser_snapshot.v2"}`)
	waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call)
	if err != nil || waiting || calls.Load() != 1 || st.calls[call.CallID].Status != domain.SupervisorToolCompleted {
		t.Fatalf("first snapshot=%+v waiting=%t calls=%d err=%v", st.calls[call.CallID], waiting, calls.Load(), err)
	}
	wire := (*wires)[0]
	if wire.called("Page.navigate") || wire.called("Target.createTarget") {
		t.Fatal("replaced existing logged-in document")
	}
	if !wire.called("Runtime.callFunctionOn") {
		t.Fatal("snapshot was not observed")
	}
}

func TestSharedBrowserAttachFailureReleasesLeaseAndAllowsFreshSession(t *testing.T) {
	for _, entry := range []string{"tool", "toolbar"} {
		t.Run(entry, func(t *testing.T) {
			service, st, _, supervisor, turn := newAgentBrowserFixture(t)
			calls, wires := sharedBrowserTestProvider(t, service)
			host := service.options.SharedPage
			cause := errors.New("cannot install network policy: private-local")
			service.options.SharedPage = func(ctx context.Context, request browserruntime.AgentBrowserStartRequest) (browserruntime.AgentBrowserAttachedPage, error) {
				page, err := host(ctx, request)
				if calls.Load() == 1 {
					page.InstallNetworkPolicy = func(context.Context, browserruntime.AgentBrowserAttachedNetworkPolicy) error { return cause }
				}
				return page, err
			}
			ctx := t.Context()
			old, err := service.authority(ctx, turn.Run.ID)
			if err != nil {
				t.Fatal(err)
			}
			const snapshot = `{"version":"browser_snapshot.v2"}`
			if entry == "tool" {
				call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserSnapshotTool, snapshot)
				waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call)
				result := st.calls[call.CallID]
				if err != nil || waiting || result.Status != domain.SupervisorToolFailed ||
					!strings.Contains(result.ResultJSON, "browser_status") || strings.Contains(result.ResultJSON, "private-local") {
					t.Fatalf("unsafe or missing failed attachment receipt: %+v err=%v", result, err)
				}
			} else {
				view, err := service.AttachSharedPage(ctx, turn.Run.ID)
				if !errors.Is(err, cause) || strings.Contains(err.Error(), "private-local") || err.Error() != view.FailureReason {
					t.Fatalf("unsafe or missing toolbar failure: %+v err=%v", view, err)
				}
			}
			view, err := service.GetStatus(ctx, turn.Run.ID)
			if err != nil || view.State != "failed" || view.SessionID != old.BrowserSessionID ||
				view.Cleanup == nil || view.Cleanup.SessionID != view.SessionID || !view.Cleanup.AgentDetached || !view.Cleanup.Complete() ||
				!view.Capabilities.CanStart || !strings.Contains(view.FailureReason, "browser_status") || strings.Contains(view.FailureReason, "private-local") ||
				calls.Load() != 1 || !(*wires)[0].lease.released.Load() || (*wires)[0].called("Page.navigate") {
				t.Fatalf("failed attachment lost cleanup or recovery: %+v err=%v", view, err)
			}
			if err := service.check(ctx, old); err == nil {
				t.Fatal("failed attachment retained its authority")
			}
			next, err := service.authorityForAdvertisement(ctx, turn.Run.ID)
			if err != nil || next.BrowserSessionID == old.BrowserSessionID || next.SessionGeneration <= old.SessionGeneration {
				t.Fatalf("fresh advertisement did not rotate the cleaned session: %v", err)
			}
			retry := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserSnapshotTool, snapshot)
			waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, retry)
			if err != nil || waiting || st.calls[retry.CallID].Status != domain.SupervisorToolCompleted ||
				calls.Load() != 2 || !(*wires)[1].called("Runtime.callFunctionOn") || (*wires)[1].called("Page.navigate") {
				t.Fatalf("fresh snapshot did not use the existing native page: %+v err=%v", st.calls[retry.CallID], err)
			}
		})
	}
}

func TestSharedBrowserToolbarAttachAndDetachPreserveRunAndRetireOldAuthority(t *testing.T) {
	service, st, _, _, _ := newAgentBrowserFixture(t)
	calls, wires := sharedBrowserTestProvider(t, service)
	before := st.base.run.Status
	first, err := service.AttachSharedPage(t.Context(), st.base.run.ID)
	if err != nil || first.SessionID == "" || first.Headless || !first.Capabilities.Available {
		t.Fatalf("attach=%+v err=%v", first, err)
	}
	if (*wires)[0].called("Runtime.callFunctionOn") || (*wires)[0].called("Page.navigate") {
		t.Fatal("toolbar attachment dispatched model content/input")
	}
	old, err := service.authority(t.Context(), st.base.run.ID)
	if err != nil {
		t.Fatal(err)
	}
	released, err := service.DetachForUser(t.Context(), st.base.run.ID, first.SessionID)
	if err != nil || released.Cleanup == nil || !released.Cleanup.AgentDetached || !released.Cleanup.Complete() {
		t.Fatalf("release=%+v err=%v", released, err)
	}
	if st.base.run.Status != before || !(*wires)[0].lease.released.Load() {
		t.Fatal("takeover changed the Run or kept old control")
	}
	next, err := service.AttachSharedPage(t.Context(), st.base.run.ID)
	if err != nil || next.SessionID == first.SessionID || next.Generation <= first.Generation || calls.Load() != 2 {
		t.Fatalf("fresh binding=%+v first=%+v calls=%d err=%v", next, first, calls.Load(), err)
	}
	if _, err := service.ExecuteAgentBrowserAction(t.Context(), toolgateway.AgentBrowserExecutionScope{Authority: old}, toolgateway.BrowserSnapshotTool, json.RawMessage(`{"version":"browser_snapshot.v2"}`)); err == nil {
		t.Fatal("rebound old durable authority to new native lease")
	}
}

func TestSharedBrowserAttachmentCannotBypassBrowserNetworkPermission(t *testing.T) {
	service, st, _, _, _ := newAgentBrowserFixture(t)
	calls, _ := sharedBrowserTestProvider(t, service)
	st.base.run.Config.BrowserNetworkAccess = domain.BrowserNetworkOff
	if _, err := service.AttachSharedPage(t.Context(), st.base.run.ID); err == nil {
		t.Fatal("manual page bypassed Run browser permission")
	}
	if calls.Load() != 0 {
		t.Fatal("permission checked after native binding")
	}
}

func TestSharedBrowserCoordinatesUseAuthorizedDurableNativeSession(t *testing.T) {
	service, st, _, supervisor, turn := newAgentBrowserFixture(t)
	_, wires := sharedBrowserTestProvider(t, service)
	view, err := service.AttachSharedPage(t.Context(), st.base.run.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []toolgateway.ToolName{toolgateway.BrowserMoveTool, toolgateway.BrowserClickTool} {
		wire := (*wires)[0]
		wire.mu.Lock()
		wire.mouseTypes = nil
		wire.mu.Unlock()
		payload := fmt.Sprintf(`{"version":%q,"point":{"x":30,"y":40,"document_epoch":%d,"viewport":{"width":800,"height":600}}}`, string(name)+".v2", view.DocumentEpoch)
		call := agentBrowserFixtureCall(t, service, st, name, payload)
		waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call)
		if err != nil || waiting || st.calls[call.CallID].Status != domain.SupervisorToolCompleted {
			t.Fatalf("native point %s: call=%+v waiting=%t err=%v", name, st.calls[call.CallID], waiting, err)
		}
		wire.mu.Lock()
		got := strings.Join(wire.mouseTypes, ",")
		wire.mu.Unlock()
		want := "mouseMoved"
		if name == toolgateway.BrowserClickTool {
			want = "mouseMoved,mousePressed,mouseReleased"
		}
		if got != want {
			t.Fatalf("%s mouse sequence=%s want=%s", name, got, want)
		}
	}
	wire := (*wires)[0]
	wire.mu.Lock()
	before := 0
	for _, m := range wire.methods {
		if m == "Input.dispatchMouseEvent" {
			before++
		}
	}
	wire.mu.Unlock()
	if before != 4 || wire.called("Target.createTarget") || wire.called("Page.navigate") {
		t.Fatalf("coordinate path escaped native page: inputs=%d", before)
	}
	stale := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserClickTool, fmt.Sprintf(`{"version":"browser_click.v2","point":{"x":30,"y":40,"document_epoch":%d,"viewport":{"width":800,"height":600}}}`, view.DocumentEpoch+1))
	_, _ = runAgentBrowserFixtureCall(t, supervisor, turn, stale)
	if st.calls[stale.CallID].Status == domain.SupervisorToolCompleted {
		t.Fatal("stale coordinate completed")
	}
	wire.mu.Lock()
	after := 0
	for _, m := range wire.methods {
		if m == "Input.dispatchMouseEvent" {
			after++
		}
	}
	wire.mu.Unlock()
	if after != before {
		t.Fatal("stale coordinate reached native page")
	}
}
