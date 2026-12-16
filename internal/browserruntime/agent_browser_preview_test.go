package browserruntime

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"html"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const previewFixtureURL = "http://127.0.0.1:8181/single-use"

func TestAgentBrowserPreviewURLRecognizesOnlyReservedLoopbackPath(t *testing.T) {
	const origin = "http://127.0.0.1:8181"
	token := rand.Text()
	path := WorkspacePreviewPathPrefix + token
	for _, target := range []string{origin + path, origin + path + "#section", origin + path + "?reload=1", origin + path + "A"} {
		if !IsWorkspacePreviewURL(target) {
			t.Errorf("missed preview address %q", target)
		}
	}
	for _, target := range []string{
		"https://example.org" + path, "http://127.0.0.1" + path, "https://127.0.0.1:8181" + path,
		origin + "/" + token, origin + "/docs" + path, origin + path + "/report",
		origin + WorkspacePreviewPathPrefix + "report", origin + path + "0", origin + "/?path=" + path,
	} {
		if IsWorkspacePreviewURL(target) {
			t.Errorf("ordinary address mistaken for a preview %q", target)
		}
	}
}

type previewTestWire struct {
	*attachedTestConnection
	binding          agentBrowserPreview
	geometry         agentBrowserPreviewGeometry
	childViewport    AgentBrowserViewport
	shellOK, sibling bool
	childWorlds      int
	queuedPress      chan struct{}
	breakAfterPress  bool
	spaceAllowed     bool
	loseSpaceFocus   bool
	keyEvents        []map[string]any
}

func (w *previewTestWire) WriteJSONContext(ctx context.Context, value any) error {
	if w.queuedPress != nil {
		var call struct {
			Method string
			Params struct{ Type string }
		}
		if err := json.Unmarshal(mustAttachedJSON(value), &call); err != nil {
			return err
		}
		if call.Method == "Input.dispatchMouseEvent" && call.Params.Type == "mousePressed" {
			close(w.queuedPress)
			<-ctx.Done()
			return ctx.Err()
		}
	}
	return w.WriteJSON(value)
}

func (w *previewTestWire) WriteJSON(value any) error {
	var call cdpWireMessage
	if err := json.Unmarshal(mustAttachedJSON(value), &call); err != nil {
		return err
	}
	var p struct {
		FrameID, FunctionDeclaration, Type string
		ExecutionContextID                 int64
	}
	if err := json.Unmarshal(call.Params, &p); err != nil {
		return err
	}
	var result any
	switch call.Method {
	case "Input.dispatchKeyEvent":
		var event map[string]any
		if err := json.Unmarshal(call.Params, &event); err != nil {
			return err
		}
		w.keyEvents = append(w.keyEvents, event)
		if w.loseSpaceFocus && p.Type == "rawKeyDown" {
			w.spaceAllowed = false
		}
	case "Input.dispatchMouseEvent":
		if w.breakAfterPress && p.Type == "mousePressed" {
			w.geometry.Rect.X++
		}
	case "Page.navigate":
		result = map[string]any{"frameId": "frame", "loaderId": "host-loader"}
		w.messages <- mustAttachedJSON(cdpWireMessage{SessionID: w.session, Method: "Page.lifecycleEvent",
			Params: json.RawMessage(`{"frameId":"frame","loaderId":"host-loader","name":"load"}`)})
	case "Page.getFrameTree":
		children := []map[string]any{{"frame": w.binding.child}}
		if w.sibling {
			children = append(children, map[string]any{"frame": w.binding.child})
		}
		result = map[string]any{"frameTree": map[string]any{"frame": w.binding.root, "childFrames": children}}
	case "Page.createIsolatedWorld":
		if p.FrameID == "child" {
			w.childWorlds++
			result = map[string]any{"executionContextId": 2}
		}
	case "Runtime.callFunctionOn":
		if p.FunctionDeclaration == agentBrowserPreviewShellFunction {
			var geometry *agentBrowserPreviewGeometry
			if w.shellOK && p.ExecutionContextID == 1 {
				geometry = &w.geometry
			}
			result = map[string]any{"result": map[string]any{"value": geometry}}
		} else if p.ExecutionContextID == 2 && p.FunctionDeclaration == agentBrowserViewportFunction {
			result = map[string]any{"result": map[string]any{"value": w.childViewport}}
		} else if p.ExecutionContextID == 2 && p.FunctionDeclaration == agentBrowserPreviewSpaceTarget {
			result = map[string]any{"result": map[string]any{"value": w.spaceAllowed}}
		} else if p.ExecutionContextID == 2 && strings.Contains(p.FunctionDeclaration, agentBrowserDocumentFunction) {
			result = map[string]any{"result": map[string]any{"value": agentBrowserPage{
				Title: "Child", Text: "Preview body", Ready: "complete",
				Layout: &AgentBrowserLayout{Viewport: w.childViewport, ScrollWidth: 920},
			}}}
		}
	case "Accessibility.getFullAXTree":
		if p.FrameID == "child" {
			result = map[string]any{"nodes": []any{map[string]any{"backendDOMNodeId": 22,
				"role": map[string]string{"value": "button"}, "name": map[string]string{"value": "Confirm"}}}}
		}
	}
	if result == nil {
		return w.attachedTestConnection.WriteJSON(value)
	}
	w.messages <- mustAttachedJSON(cdpWireMessage{ID: call.ID, SessionID: call.SessionID, Result: mustAttachedJSON(result)})
	return nil
}

func previewFixture(t *testing.T) (*AgentBrowserRuntime, *previewTestWire) {
	t.Helper()
	req, page, wire, _, _ := attachedFixture(t)
	p := &previewTestWire{attachedTestConnection: wire, shellOK: true, binding: agentBrowserPreview{
		root:  agentBrowserPreviewFrame{ID: "frame", LoaderID: "host-loader", URL: previewFixtureURL},
		child: agentBrowserPreviewFrame{ID: "child", ParentID: "frame", LoaderID: "child-loader", URL: "about:srcdoc"},
	}}
	p.childViewport = AgentBrowserViewport{Width: 800, Height: 600}
	p.geometry = agentBrowserPreviewGeometry{Outer: p.childViewport, Viewport: p.childViewport, Rect: AgentBrowserRect{Width: 800, Height: 600}}
	page.Connection = p
	r, err := AttachAgentBrowser(t.Context(), req, page)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = r.Close(context.Background()) })
	return r, p
}

func TestAgentBrowserPreviewOnlyTrustedNavigationBindsChild(t *testing.T) {
	r, wire := previewFixture(t)
	ctx := t.Context()
	checkOrdinary := func() {
		t.Helper()
		count := wire.childWorlds
		if _, err := r.Navigate(ctx, previewFixtureURL); err != nil {
			t.Fatal(err)
		}
		snapshot, err := r.Snapshot(ctx)
		if err != nil || len(snapshot.Elements) != 0 || snapshot.Text != "" || wire.childWorlds != count {
			t.Fatalf("ordinary URL inherited child control: %+v %v", snapshot, err)
		}
	}
	checkOrdinary()
	nav, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, nil)
	if err != nil || nav.ViewportMode != AgentBrowserSharedViewport || wire.called("Emulation.setDeviceMetricsOverride") {
		t.Fatalf("workspace preview navigation: %+v %v", nav, err)
	}
	snap, err := r.Snapshot(ctx)
	if err != nil || snap.Title != "Child" || snap.Text != "Preview body" || snap.Layout == nil || snap.Layout.ScrollWidth != 920 ||
		snap.CanonicalURL != previewFixtureURL || len(snap.Elements) != 1 || snap.FramesSupported {
		t.Fatalf("missing isolated preview document: %+v %v", snap, err)
	}
	if _, err := r.Click(ctx, snap.SnapshotID, snap.Elements[0].Ref); err != nil || len(wire.mouse) != 3 {
		t.Fatalf("bounded click failed: %v", err)
	}
	checkOrdinary()
}

func TestAgentBrowserPreviewMapsChildToNativePaneAndCropsDevicePixels(t *testing.T) {
	r, wire := previewFixture(t)
	ctx := t.Context()
	size := AgentBrowserViewport{Width: 400, Height: 1200}
	wire.childViewport = size
	wire.geometry.Viewport = size
	wire.geometry.Rect = AgentBrowserRect{X: 300, Width: 200, Height: 600}
	nav, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, &size)
	if err != nil || nav.Viewport == nil || *nav.Viewport != size || nav.ViewportMode != AgentBrowserPreviewViewport ||
		wire.called("Emulation.setDeviceMetricsOverride") {
		t.Fatalf("sized preview navigation: %+v %v", nav, err)
	}
	snap, err := r.Snapshot(ctx)
	if err != nil || snap.Layout == nil || snap.Layout.Viewport != size || len(snap.Elements) != 1 {
		t.Fatalf("sized preview layout: %+v %v", snap, err)
	}
	shot, err := r.Screenshot(ctx)
	sum := sha256.Sum256(shot.PNG)
	if err != nil || shot.Viewport == nil || *shot.Viewport != size || shot.ImageWidth != 400 || shot.ImageHeight != 1200 ||
		shot.Bytes != len(shot.PNG) || shot.SHA256 != hex.EncodeToString(sum[:]) {
		t.Fatalf("incorrect device crop %dx%d, viewport=%v, err=%v", shot.ImageWidth, shot.ImageHeight, shot.Viewport, err)
	}
	if _, err := r.Click(ctx, snap.SnapshotID, snap.Elements[0].Ref); err != nil {
		t.Fatal(err)
	}
	point := AgentBrowserPoint{X: 100, Y: 1100, Viewport: size, DocumentEpoch: shot.DocumentEpoch}
	if _, err := r.ClickPoint(ctx, point); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Scroll(ctx, 0, 400); err != nil {
		t.Fatal(err)
	}
	if len(wire.mouse) != 7 {
		t.Fatalf("unexpected mouse sequence: %v", wire.mouse)
	}
	for i, p := range wire.mouse {
		x, y := 320., 15.
		if i >= 3 {
			x, y = 350, 550
		}
		if i == 6 {
			x, y = 400, 300
		}
		if p["x"] != x || p["y"] != y {
			t.Fatalf("event %d: got %v, expected %v,%v", i, p, x, y)
		}
	}
	r.onEvent(cdpWireMessage{SessionID: wire.session, Method: "Page.frameResized"})
	if _, err := r.MovePointer(ctx, point); !errors.Is(err, ErrAgentBrowserStaleReference) || len(wire.mouse) != 7 {
		t.Fatalf("old point survived pane resize: %v", err)
	}
	wire.geometry.Outer.Width = 500
	wire.geometry.Rect.X = 150
	point.DocumentEpoch = r.Status().DocumentEpoch
	if _, err := r.MovePointer(ctx, point); err != nil || len(wire.mouse) != 8 || wire.mouse[7]["x"] != 200. {
		t.Fatalf("mapping did not follow the resized pane: %v, %v", wire.mouse, err)
	}
	// A subsequent ordinary URL must not inherit the previous transform,
	// even when a valid size is requested again on the same shared page.
	ordinary, err := r.NavigateWithViewport(ctx, previewFixtureURL, size)
	if err != nil || ordinary.ViewportMode != AgentBrowserSharedViewport || ordinary.Viewport == nil ||
		*ordinary.Viewport != (AgentBrowserViewport{Width: 800, Height: 600}) || wire.called("Emulation.setDeviceMetricsOverride") {
		t.Fatalf("ordinary page inherited a preview viewport: %+v, %v", ordinary, err)
	}
	point = AgentBrowserPoint{X: 80, Y: 150, Viewport: *ordinary.Viewport, DocumentEpoch: ordinary.DocumentEpoch}
	if _, err := r.MovePointer(ctx, point); err != nil || len(wire.mouse) != 9 || wire.mouse[8]["x"] != point.X || wire.mouse[8]["y"] != point.Y {
		t.Fatalf("ordinary page inherited a preview transform: %v, %v", wire.mouse, err)
	}
}

func TestAgentBrowserPreviewPointerRejectsImageDimensions(t *testing.T) {
	r, wire := previewFixture(t)
	ctx := t.Context()
	css := AgentBrowserViewport{Width: 1440, Height: 1000}
	pixels := AgentBrowserViewport{Width: 1084, Height: 753}
	wire.childViewport = css
	wire.geometry = agentBrowserPreviewGeometry{
		Outer: pixels, Viewport: css, Rect: AgentBrowserRect{Width: 1084, Height: 753},
	}
	nav, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, &css)
	if err != nil {
		t.Fatal(err)
	}
	point := AgentBrowserPoint{X: 542, Y: 376.5, Viewport: pixels, DocumentEpoch: nav.DocumentEpoch}
	for _, input := range []func(context.Context, AgentBrowserPoint) (AgentBrowserInteraction, error){r.MovePointer, r.ClickPoint} {
		result, err := input(ctx, point)
		if !errors.Is(err, ErrAgentBrowserViewportMismatch) || !errors.Is(err, ErrAgentBrowserStaleReference) ||
			result.Dispatched || len(wire.mouse) != 0 {
			t.Errorf("mismatched CSS viewport: dispatched=%t events=%d err=%v", result.Dispatched, len(wire.mouse), err)
		}
	}
	point.Viewport, point.X, point.Y = css, 720, 500
	if _, err := r.ClickPoint(ctx, point); err != nil || len(wire.mouse) != 3 ||
		wire.mouse[1]["x"] != 542. || wire.mouse[1]["y"] != 376.5 {
		t.Fatalf("corrected CSS point failed: %v, %v", wire.mouse, err)
	}
}

func TestAgentBrowserPreviewRefusesWrongFrameDimensions(t *testing.T) {
	for _, mismatch := range []string{"shell", "child", "position", "scale", "implicit"} {
		t.Run(mismatch, func(t *testing.T) {
			r, wire := previewFixture(t)
			size := &AgentBrowserViewport{Width: 390, Height: 500}
			wire.geometry.Viewport, wire.childViewport = *size, *size
			wire.geometry.Rect = AgentBrowserRect{X: 205, Y: 50, Width: 390, Height: 500}
			switch mismatch {
			case "shell":
				wire.geometry.Viewport.Width++
			case "child":
				wire.childViewport.Height++
			case "position":
				wire.geometry.Rect.X++
			case "scale":
				wire.geometry.Rect.Height--
			case "implicit":
				size = nil
			}
			if _, err := r.NavigateWorkspacePreview(t.Context(), previewFixtureURL, size); !errors.Is(err, ErrAgentBrowserTargetChanged) {
				t.Fatalf("invalid geometry accepted: %v", err)
			}
			if snap, err := r.Snapshot(t.Context()); err != nil || len(snap.Elements) != 0 {
				t.Fatalf("invalid preview exposed child references: %+v %v", snap, err)
			}
		})
	}
}

func TestAgentBrowserPreviewRefusesGeometryDriftDuringInput(t *testing.T) {
	r, wire := previewFixture(t)
	ctx := t.Context()
	size := wire.childViewport
	nav, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, &size)
	if err != nil {
		t.Fatal(err)
	}
	point := AgentBrowserPoint{X: 40, Y: 50, Viewport: size, DocumentEpoch: nav.DocumentEpoch}
	wire.childViewport.Height--
	if _, err := r.MovePointer(ctx, point); !errors.Is(err, ErrAgentBrowserStaleReference) ||
		errors.Is(err, ErrAgentBrowserViewportMismatch) || len(wire.mouse) != 0 {
		t.Fatalf("mismatched viewport dispatched input: %v", err)
	}
	wire.childViewport = size
	wire.breakAfterPress = true
	_, err = r.ClickPoint(ctx, point)
	var action *AgentBrowserActionError
	if !errors.As(err, &action) || !action.OutcomeUnknown || !action.Dispatched || len(wire.mouse) != 2 || wire.mouse[1]["type"] != "mousePressed" {
		t.Fatalf("partial click was not fenced as unknown: %v, %v", wire.mouse, err)
	}
}

func TestAgentBrowserPreviewRefusesForeignFrameOrShell(t *testing.T) {
	for name, change := range map[string]func(*previewTestWire){
		"loader replaced during navigation": func(w *previewTestWire) { w.binding.root.LoaderID = "other" },
		"other URL":                         func(w *previewTestWire) { w.binding.root.URL += "-other" },
		"other main frame":                  func(w *previewTestWire) { w.binding.root.ID = "other" },
		"other parent":                      func(w *previewTestWire) { w.binding.child.ParentID = "other" },
		"external child":                    func(w *previewTestWire) { w.binding.child.URL = "https://example.org" },
		"missing loader":                    func(w *previewTestWire) { w.binding.child.LoaderID = "" },
		"sibling":                           func(w *previewTestWire) { w.sibling = true },
		"invalid sandbox":                   func(w *previewTestWire) { w.shellOK = false },
	} {
		t.Run(name, func(t *testing.T) {
			r, wire := previewFixture(t)
			change(wire)
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if _, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, nil); err == nil || errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("invalid shell was accepted or timed out: %v", err)
			}
			if _, err := r.Snapshot(t.Context()); err != nil || wire.childWorlds != 0 {
				t.Fatalf("invalid shell reached child context: %v", err)
			}
		})
	}
}

func TestAgentBrowserPreviewDocumentChangeRevokesReferences(t *testing.T) {
	for _, event := range []string{"Page.frameStartedLoading", "Page.frameDetached", "Page.frameNavigated", "Page.navigatedWithinDocument", "child loader changed without event", "main loader changed without event"} {
		t.Run(event, func(t *testing.T) {
			r, wire := previewFixture(t)
			ctx := t.Context()
			if _, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, nil); err != nil {
				t.Fatal(err)
			}
			snap, err := r.Snapshot(ctx)
			if err != nil || len(snap.Elements) != 1 {
				t.Fatal("missing child control", err)
			}
			switch event {
			case "child loader changed without event":
				wire.binding.child.LoaderID = "replacement"
			case "main loader changed without event":
				wire.binding.root.LoaderID = "replacement"
			default:
				r.onEvent(cdpWireMessage{SessionID: wire.session, Method: event,
					Params: json.RawMessage(`{"frameId":"child","frame":{"id":"child","parentId":"frame","loaderId":"replacement","url":"about:srcdoc"}}`)})
			}
			if _, err := r.Click(ctx, snap.SnapshotID, snap.Elements[0].Ref); !errors.Is(err, ErrAgentBrowserStaleReference) || len(wire.mouse) != 0 {
				t.Fatalf("stale child input dispatched: %v", err)
			}
			if got, err := r.Snapshot(ctx); err != nil || len(got.Elements) != 0 {
				t.Fatalf("replacement page inherited child access: %+v %v", got, err)
			}
		})
	}
}

func TestAgentBrowserPreviewDetachedChildCancelsQueuedClick(t *testing.T) {
	r, wire := previewFixture(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if _, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, nil); err != nil {
		t.Fatal(err)
	}
	snap, err := r.Snapshot(ctx)
	if err != nil || len(snap.Elements) != 1 {
		t.Fatal("missing child control", err)
	}
	wire.queuedPress = make(chan struct{})
	done := make(chan error, 1)
	go func() {
		_, err := r.Click(ctx, snap.SnapshotID, snap.Elements[0].Ref)
		done <- err
	}()
	select {
	case <-wire.queuedPress:
	case <-ctx.Done():
		t.Fatal("child click never reached native queue")
	}
	r.onEvent(cdpWireMessage{SessionID: wire.session, Method: "Page.frameDetached", Params: json.RawMessage(`{"frameId":"child"}`)})
	select {
	case err := <-done:
		var action *AgentBrowserActionError
		if !errors.Is(err, context.Canceled) || !errors.As(err, &action) || action.Dispatched || action.OutcomeUnknown ||
			len(wire.mouse) != 1 || wire.mouse[0]["type"] != "mouseMoved" {
			t.Fatalf("queued child press survived document removal: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("detaching child did not invalidate queued click")
	}
}

func TestAgentBrowserPreviewSpacePinsFrameAndSendsNoText(t *testing.T) {
	r, wire := previewFixture(t)
	ctx := t.Context()
	if _, err := r.Navigate(ctx, previewFixtureURL); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Key(ctx, "Space"); !errors.Is(err, ErrBrowserRuntimeBoundary) {
		t.Fatalf("ordinary URL accepted Space: %v", err)
	}
	if _, err := r.NavigateWorkspacePreview(ctx, previewFixtureURL, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Key(ctx, "Space"); !errors.Is(err, ErrAgentBrowserTargetChanged) {
		t.Fatalf("uncertain focus accepted Space: %v", err)
	}
	wire.spaceAllowed = true
	for _, key := range []string{" ", "space", "Spacebar", "x", "Shift+Space"} {
		if _, err := r.Key(ctx, key); !errors.Is(err, ErrBrowserRuntimeBoundary) {
			t.Fatalf("unexpected key %q accepted: %v", key, err)
		}
	}
	if _, err := r.Key(ctx, "Space"); err != nil {
		t.Fatal(err)
	}
	wire.binding.child.LoaderID = "replacement"
	if _, err := r.Key(ctx, "Space"); !errors.Is(err, ErrAgentBrowserStaleReference) {
		t.Fatalf("replacement preview accepted Space: %v", err)
	}
	if len(wire.keyEvents) != 2 || wire.called("Input.insertText") {
		t.Fatalf("unexpected key dispatch: %v", wire.keyEvents)
	}
	for i, kind := range []string{"rawKeyDown", "keyUp"} {
		event := wire.keyEvents[i]
		if len(event) != 4 || event["type"] != kind || event["code"] != "Space" || event["key"] != " " || event["windowsVirtualKeyCode"] != float64(32) {
			t.Fatalf("unexpected Space fields: %v", event)
		}
	}
}

func TestAgentBrowserPreviewSpaceLosingFocusAfterPressIsUnknown(t *testing.T) {
	r, wire := previewFixture(t)
	if _, err := r.NavigateWorkspacePreview(t.Context(), previewFixtureURL, nil); err != nil {
		t.Fatal(err)
	}
	wire.spaceAllowed, wire.loseSpaceFocus = true, true
	_, err := r.Key(t.Context(), "Space")
	var action *AgentBrowserActionError
	if !errors.As(err, &action) || !action.Dispatched || !action.OutcomeUnknown || len(wire.keyEvents) != 1 {
		t.Fatalf("partial Space action was not fenced: %v, events %v", err, wire.keyEvents)
	}
	if _, err = r.Key(t.Context(), "Space"); err == nil || len(wire.keyEvents) != 1 {
		t.Fatal("repeated key after unknown outcome")
	}
}

func TestAgentBrowserPreviewRealSpaceKey(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; sandbox allow-scripts")
		_, _ = io.WriteString(w, `<!doctype html><style>html,body,iframe{display:block;margin:0;border:0;width:100%;height:100%}</style>
<body><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" onload="document.documentElement.dataset.preview='ready'"
srcdoc="<!doctype html><body style='height:100vh'>
<button>Play</button><input><textarea></textarea><div contenteditable='true'>Editable</div><p>Waiting</p>
<script>
const button=document.querySelector('button'),out=document.querySelector('p');
let clicks=0;
button.onclick=()=>{button.textContent=++clicks%2?'Pause':'Play';};
document.addEventListener('focusin',e=>{if(e.target!==button)out.textContent='Focused '+e.target.tagName;});
document.onkeydown=e=>{
 if(e.code!=='Space')return;
 out.textContent=e.isTrusted&&e.key===' '&&!e.altKey&&!e.ctrlKey&&!e.metaKey&&!e.shiftKey?'Space on '+e.target.tagName:'Unexpected';
 if(e.target===document.body){e.preventDefault();button.focus();button.click();}
};
document.oninput=()=>{out.textContent='Inserted text';};
</script>"></iframe>`)
	}))
	defer site.Close()
	ctx := t.Context()
	if _, err := r.NavigateWorkspacePreview(ctx, site.URL+"/test", nil); err != nil {
		t.Fatal(err)
	}
	key := func(name string) {
		t.Helper()
		if result, err := r.Key(ctx, name); err != nil || !result.Dispatched {
			t.Fatalf("dispatch %s: %+v %v", name, result, err)
		}
	}
	check := func(label, event string) AgentBrowserSnapshot {
		t.Helper()
		snap, err := r.Snapshot(ctx)
		if err != nil || snap.Layout == nil || !strings.Contains(snap.Text, label) || !strings.Contains(snap.Text, event) {
			t.Fatalf("want %s and %s, observed %q: %v", label, event, snap.Text, err)
		}
		return snap
	}
	key("Tab")
	key("Space")
	check("Pause", "Space on BUTTON")
	key("Space")
	snap := check("Play", "Space on BUTTON")
	for _, target := range []string{"INPUT", "TEXTAREA", "DIV"} {
		key("Tab")
		check("Play", "Focused "+target)
		if _, err := r.Key(ctx, "Space"); !errors.Is(err, ErrAgentBrowserTargetChanged) {
			t.Fatalf("Space allowed on %s: %v", target, err)
		}
		check("Play", "Focused "+target)
	}
	if _, err := r.ClickPoint(ctx, AgentBrowserPoint{X: 50, Y: 300, DocumentEpoch: snap.DocumentEpoch, Viewport: snap.Layout.Viewport}); err != nil {
		t.Fatal(err)
	}
	key("Space")
	check("Pause", "Space on BODY")
	if _, err := r.Navigate(ctx, site.URL+"/ordinary"); err != nil {
		t.Fatal(err)
	}
	key("Tab")
	if _, err := r.Key(ctx, "Space"); !errors.Is(err, ErrBrowserRuntimeBoundary) {
		t.Fatalf("ordinary navigation inherited Space: %v", err)
	}
}

func previewEvidenceSite(t *testing.T, pages map[string]string) string {
	t.Helper()
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, ok := pages[req.URL.Path]
		if !ok {
			http.NotFound(w, req)
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; sandbox allow-scripts")
		if req.URL.Path == "/ordinary" {
			_, _ = io.WriteString(w, "<!doctype html><body>"+body)
			return
		}
		_, _ = io.WriteString(w, `<!doctype html><style>html,body,iframe{display:block;margin:0;border:0;width:100%;height:100%}</style>
<body><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" onload="document.documentElement.dataset.preview='ready'"
srcdoc="<!doctype html><body>`+html.EscapeString(body)+`"></iframe>`)
	}))
	t.Cleanup(site.Close)
	return site.URL
}

func TestAgentBrowserPreviewSVGGroupsYieldToControlBudget(t *testing.T) {
	s := AgentBrowserSnapshot{
		Text:   strings.Repeat("<", 16384),
		Layout: &AgentBrowserLayout{Nodes: []AgentBrowserLayoutNode{{Tag: "button"}}, Coverage: "Preview."},
	}
	refs := map[string]agentBrowserRef{}
	for _, ch := range "abcdefgh" {
		ref := string(ch)
		s.Elements = append(s.Elements, AgentBrowserElement{Ref: ref, Name: strings.Repeat("<", 450)})
		refs[ref] = agentBrowserRef{}
	}
	before, err := json.Marshal(s)
	if err != nil || len(before) >= 120*1024 {
		t.Fatalf("base snapshot too large: %d bytes, %v", len(before), err)
	}
	s.Layout.Coverage += agentBrowserSVGGroupsCoverage
	s.Layout.SVGGroups = &AgentBrowserSVGGroups{}
	for range 16 {
		s.Layout.SVGGroups.Boxes = append(s.Layout.SVGGroups.Boxes, AgentBrowserSVGGroup{
			ID: strings.Repeat("a", 160), Rect: [4]float64{0, 0, 10, 10},
		})
	}
	if err := boundAgentBrowserSnapshot(&s, refs); err != nil || !s.Truncated || !s.Layout.Truncated ||
		s.Layout.SVGGroups != nil || s.Layout.Coverage != "Preview." || len(s.Text) != 16384 ||
		len(s.Layout.Nodes) != 1 || len(s.Elements) != 8 || len(refs) != 8 {
		t.Fatalf("drawing detail displaced the base snapshot: %v", err)
	}
}

func TestAgentBrowserPreviewRealNamedSVGGroups(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	const start = `<style>body{margin:0}svg{display:block;margin:10px 0 0 20px}</style><svg width="320" height="200" viewBox="0 0 160 100">`
	const shape = `<rect width="4" height="4"/>`
	const support = `<g id="support" transform="translate(20 55)"><rect width="80" height="8"/></g>`
	const end = `</svg><button onclick="document.getElementById('figure').setAttribute('transform','translate(30 40)')">Align</button>`
	body := start + "<defs>" + strings.Repeat("<g/>", 1100) + `<g id="definition">` + shape + `</g></defs>
<mask><g id="mask">` + shape + `</g></mask><clipPath><g id="clip">` + shape + `</g></clipPath>
<symbol><g id="symbol">` + shape + `</g></symbol><pattern><g id="pattern">` + shape + `</g></pattern>
<g opacity="0"><g id="faded">` + shape + `</g></g><g id="hidden" visibility="hidden">` + shape + `</g>
<g id="offscreen" transform="translate(0 300)">` + shape + `</g><g id="empty"/>` + support +
		`<g><g id="figure" transform="translate(30 68)" aria-label="private-label"><title>private-title</title><rect width="40" height="15"/></g></g>` + end
	many := start
	for _, ch := range "abcdefghijklmnopq" {
		many += `<g id="` + string(ch) + `">` + shape + "</g>"
	}
	secret := "sk-" + strings.Repeat("x", 24)
	site := previewEvidenceSite(t, map[string]string{
		"/groups": body, "/ordinary": body, "/plain": "<button>Align</button>",
		"/many":       many + end,
		"/limit":      start + support + strings.Repeat("<path/>", 1024) + `<g id="late">` + shape + "</g>" + end,
		"/candidates": start + support + strings.Repeat(`<g id="hidden" display="none"/>`, 64) + end,
		"/names":      start + `<g id="` + strings.Repeat("x", 161) + `">` + shape + `</g><g id="` + secret + `">` + shape + "</g>" + end,
	})
	ctx := t.Context()
	for _, path := range []string{"/groups", "/many", "/limit", "/candidates", "/names", "/plain", "/ordinary"} {
		var err error
		if path == "/ordinary" {
			_, err = r.Navigate(ctx, site+path)
		} else {
			_, err = r.NavigateWorkspacePreview(ctx, site+path, &AgentBrowserViewport{Width: 390, Height: 500})
		}
		if err != nil {
			t.Fatalf("navigate %s: %v", path, err)
		}
		snap, err := r.Snapshot(ctx)
		if err != nil || snap.Layout == nil {
			t.Fatalf("snapshot %s: %v", path, err)
		}
		groups := snap.Layout.SVGGroups
		if path == "/plain" || path == "/ordinary" {
			raw, _ := json.Marshal(snap.Layout)
			if groups != nil || strings.Contains(string(raw), "svg_groups") {
				t.Errorf("unexpected group disclosure on %s", path)
			}
			continue
		}
		if groups == nil || !strings.Contains(snap.Layout.Coverage, "svg_groups") || !strings.Contains(snap.Layout.Coverage, "contact") {
			t.Errorf("missing group coverage on %s", path)
			continue
		}
		raw, err := json.Marshal(groups)
		if err != nil || strings.Contains(string(raw), "private-") || strings.Contains(string(raw), secret) || strings.Contains(string(raw), `"ref"`) {
			t.Fatalf("unsafe group evidence on %s", path)
		}
		t.Logf("%s group bytes=%d boxes=%d truncated=%t", path, len(raw), len(groups.Boxes), groups.Truncated)
		button := agentBrowserElementByName(t, snap, "Align")
		if snap.Layout.Truncated || len(snap.Layout.Nodes) != 2 || snap.Layout.Nodes[1].Tag != "button" {
			t.Fatalf("geometry consumed the control budget on %s", path)
		}
		switch path {
		case "/groups":
			if groups.Truncated || len(groups.Boxes) != 2 ||
				groups.Boxes[0] != (AgentBrowserSVGGroup{ID: "support", Rect: [4]float64{60, 120, 160, 16}}) ||
				groups.Boxes[1] != (AgentBrowserSVGGroup{ID: "figure", Rect: [4]float64{80, 146, 80, 30}}) {
				t.Fatalf("unexpected viewport CSS group boxes: %s", raw)
			}
			if _, err := r.Click(ctx, snap.SnapshotID, button.Ref); err != nil {
				t.Fatal(err)
			}
			next, err := r.Snapshot(ctx)
			if err != nil || next.Layout == nil || next.Layout.SVGGroups == nil || len(next.Layout.SVGGroups.Boxes) != 2 ||
				next.Layout.SVGGroups.Boxes[1].Rect != [4]float64{80, 90, 80, 30} {
				t.Fatal("stale geometry after moving the figure", err)
			}
		case "/many":
			if !groups.Truncated || len(groups.Boxes) != 16 || groups.Boxes[15].ID != "p" {
				t.Fatal("missing group result bound")
			}
		case "/limit", "/candidates":
			if !groups.Truncated || len(groups.Boxes) != 1 || groups.Boxes[0].ID != "support" {
				t.Fatal("missing group scan bound")
			}
		case "/names":
			if !groups.Truncated || len(groups.Boxes) != 1 || !strings.Contains(groups.Boxes[0].ID, "[REDACTED") {
				t.Fatal("missing ID length bound or redaction")
			}
		}
	}
}

func TestAgentBrowserPreviewRealSVGLayoutAndFollowingButton(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	const start = `<style>body{margin:0}svg,button{display:block}button{width:160px;height:60px;border:0;background:#00aa44}</style>
<div><div><svg width='300' height='840' id='drawing'><a href='#detail' aria-label='Shape'><rect width='60' height='40'/></a>
<path title='inside' d='M--5 10'/>`
	const end = `</svg></div></div><button>Play</button><script>onscroll=()=>{if(scrollY>=400)document.title='Scrolled'}</script>`
	body := start + strings.Repeat(`<path d='M1 2'/>`, 300) + end
	site := previewEvidenceSite(t, map[string]string{"/drawing": body, "/ordinary": body})
	viewport := AgentBrowserViewport{Width: 390, Height: 500}
	ctx := t.Context()
	if _, err := r.NavigateWorkspacePreview(ctx, site+"/drawing", &viewport); err != nil {
		t.Fatal(err)
	}
	first, err := r.Snapshot(ctx)
	if err != nil || first.Layout == nil {
		t.Fatal("missing drawing layout", err)
	}
	agentBrowserElementByName(t, first, "Shape")
	if first.Layout.Truncated || first.Layout.Scanned > 10 || len(first.Layout.Nodes) != 1 ||
		first.Layout.Nodes[0].Tag != "svg" || first.Layout.Nodes[0].ID != "drawing" ||
		first.Layout.Nodes[0].Rect.Height != 840 || first.Layout.Nodes[0].VisibleRect.Height != 500 ||
		!strings.Contains(first.Layout.Coverage, "SVG outer boxes only") {
		t.Errorf("unexpected SVG scan: scanned=%d truncated=%t nodes=%+v", first.Layout.Scanned, first.Layout.Truncated, first.Layout.Nodes)
	}
	if hints := first.Layout.SVGParse; hints == nil || len(hints.Unparsed) != 1 || hints.Unparsed[0].Tag != "path" {
		t.Fatal("skipping SVG layout descendants lost independent parse evidence")
	}
	if _, err := r.Scroll(ctx, 0, 900); err != nil {
		t.Fatal(err)
	}
	after := agentBrowserWaitSnapshot(t, r, func(s AgentBrowserSnapshot) bool { return s.Title == "Scrolled" })
	agentBrowserElementByName(t, after, "Play")
	if after.Layout == nil || after.Layout.Truncated || len(after.Layout.Nodes) != 2 || after.Layout.Nodes[1].Tag != "button" {
		t.Fatalf("missing button geometry after scrolling: %+v", after.Layout)
	}
	rect := after.Layout.Nodes[1].VisibleRect
	if rect != (AgentBrowserRect{Y: 440, Width: 160, Height: 60}) {
		t.Fatalf("unexpected visible button: %+v", rect)
	}
	shot, err := r.Screenshot(ctx)
	if err != nil || shot.Viewport == nil || *shot.Viewport != viewport {
		t.Fatal("missing screenshot", err)
	}
	img, err := png.Decode(bytes.NewReader(shot.PNG))
	if err != nil {
		t.Fatal(err)
	}
	x := int(rect.X+12) * shot.ImageWidth / viewport.Width
	y := int(rect.Y+12) * shot.ImageHeight / viewport.Height
	red, green, blue, _ := img.At(x, y).RGBA()
	if red > 0x1000 || green < 0x9000 || blue < 0x3000 || blue > 0x6000 {
		t.Fatalf("button position does not match PNG: %x %x %x", red, green, blue)
	}
	t.Logf("scanned=%d nodes=%d button=%+v PNG pixel=(%d,%d) RGB=%02x%02x%02x", after.Layout.Scanned, len(after.Layout.Nodes), rect, x, y, red>>8, green>>8, blue>>8)
	if _, err := r.Navigate(ctx, site+"/ordinary"); err != nil {
		t.Fatal(err)
	}
	ordinary, err := r.Snapshot(ctx)
	if err != nil || ordinary.Layout == nil || !ordinary.Layout.Truncated || ordinary.Layout.Scanned != 256 ||
		strings.Contains(ordinary.Layout.Coverage, "SVG outer boxes only") {
		t.Fatal("ordinary page layout budget changed", err)
	}
}

func TestAgentBrowserPreviewRealAnimationEvidence(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	const missing = `<style>g{animation-duration:var(--speed);animation-iteration-count:infinite}</style>
<svg style='--speed:3s'><g style='animation-name:private-keyframes'><circle r='10'/></g></svg>`
	const defined = `<style>@keyframes spin{to{opacity:.5}}div{animation:spin 30s linear infinite}</style>`
	tests := []struct {
		path, body string
		state      string
	}{
		{"/static", `<svg><circle r='2'/></svg>`, "zero"},
		{"/missing", strings.Repeat("<i></i>", 103) + missing, "missing"},
		{"/inline", `<div style='animation:private-keyframes 2s infinite'></div>`, "missing"},
		{"/disabled", `<style>div{animation:private-keyframes 10s}div{animation:none}</style><div></div>`, "zero"},
		{"/duration", `<div style='animation:private-keyframes 0s'></div>`, "zero"},
		{"/inactive", `<style>.unused{animation:private-keyframes 2s infinite}</style><div></div>`, "zero"},
		{"/ended", defined + `<div style='animation:spin 1s -5s'></div>`, "zero"},
		{"/layer", `<style>@layer test{@media all{@keyframes spin{to{opacity:.5}}}}</style>` + missing, "zero"},
		{"/limit", "<style>" + strings.Repeat("div{color:red}", 513) + "</style>" + missing, "zero"},
		{"/late", strings.Repeat("<i></i>", 512) + missing, "zero"},
		{"/other", `<canvas></canvas><script>requestAnimationFrame(()=>{});</script>
<svg><circle r='2'><animate attributeName='r' to='4' dur='20s'/></circle></svg>`, "zero"},
		{"/css", defined + `<div></div>`, "running"},
		{"/paused", defined + `<div style='animation-play-state:paused'></div>`, "paused"},
		{"/transition", `<div style='transition:opacity 30s'></div>
<script>const box=document.querySelector('div');void box.offsetWidth;box.style.opacity='.5';</script>`, "running"},
		{"/finished", `<div></div><script>document.querySelector('div').animate([{opacity:0},{opacity:1}],{duration:20,fill:'forwards'}).finish()</script>`, "finished"},
		{"/ordinary", missing, "absent"},
	}
	pages := make(map[string]string)
	for _, tc := range tests {
		pages[tc.path] = tc.body + `<script>if(matchMedia('(prefers-reduced-motion: reduce)').matches)document.body.append('Reduced motion');</script>`
	}
	site := previewEvidenceSite(t, pages)
	for _, tc := range tests {
		var err error
		if tc.path == "/ordinary" {
			_, err = r.Navigate(t.Context(), site+tc.path)
		} else {
			_, err = r.NavigateWorkspacePreview(t.Context(), site+tc.path, nil)
		}
		if err != nil {
			t.Fatalf("navigate %s: %v", tc.path, err)
		}
		start := time.Now()
		snap, err := r.Snapshot(t.Context())
		if err != nil || snap.Layout == nil {
			t.Fatalf("snapshot %s: %v", tc.path, err)
		}
		raw, err := json.Marshal(snap.Layout)
		var layout struct{ Animations json.RawMessage }
		if err != nil || json.Unmarshal(raw, &layout) != nil || strings.Contains(string(raw), "private-keyframes") {
			t.Fatalf("unsafe animation evidence for %s", tc.path)
		}
		t.Logf("%s snapshot %s animation bytes %d: %s", tc.path, time.Since(start), len(layout.Animations), layout.Animations)
		if tc.state == "absent" {
			if layout.Animations != nil {
				t.Error("ordinary page received preview animation evidence")
			}
			continue
		}
		var counts map[string]any
		if json.Unmarshal(layout.Animations, &counts) != nil {
			t.Errorf("missing animation evidence for %s", tc.path)
			continue
		}
		for _, state := range []string{"running", "paused", "finished"} {
			want := float64(0)
			if tc.state == state {
				want = 1
			}
			if counts[state] != want {
				t.Errorf("%s expected %s=%v", tc.path, state, want)
			}
		}
		wantHint := tc.state == "missing" && !strings.Contains(snap.Text, "Reduced motion")
		if got, present := counts["css_named_without_keyframes"]; present != wantHint || present && got != true {
			t.Errorf("%s incorrect missing keyframes hint", tc.path)
		}
	}
}

func TestAgentBrowserPreviewRealSVGTransformOverlaps(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	const css = `<style>
@keyframes private-spin{from{transform:rotate(0deg)}50%{transform:rotate(30deg)}to{transform:rotate(0deg)}}
@keyframes private-fade{from{opacity:1}to{opacity:.5}}
.spin{animation:private-spin 20s infinite}.fade{animation:private-fade 20s infinite}
</style>`
	const shape = `<rect width="10" height="12"/>`
	const placed = `<g class="spin" transform="translate(30 20)">` + shape + `</g>`
	const animated = `<svg><g transform="translate(30 20)">` + shape + `</g></svg>
<script>const g=document.querySelector('g'), frames=[{transform:'rotate(0deg)'},{transform:'rotate(45deg)'}];
const options={duration:20000,iterations:Infinity};`
	tests := []struct {
		path, body      string
		total, overlaps int
		truncated       bool
	}{
		{"/replace", css + "<svg>" + placed + placed + "</svg>", 2, 2, false},
		{"/css-add", css + `<style>.spin{animation-composition:add}</style><svg>` + placed + "</svg>", 1, 0, false},
		{"/empty-transform", css + `<svg><g transform="" class="spin">` + shape + "</g></svg>", 1, 0, false},
		{"/separate", css + `<svg><g transform="translate(30 20)"><g class="spin">` + shape + `</g></g>
<rect transform="translate(20 10)" class="fade" width="10" height="10"/></svg>
<div class="spin" transform="translate(20 30)"></div>`, 3, 0, false},
		{"/wa-add", animated + `g.animate(frames,{...options,composite:'add'});</script>`, 1, 0, false},
		{"/wa-accumulate", animated + `g.animate(frames,{...options,composite:'accumulate'});</script>`, 1, 0, false},
		{"/frame-add", animated + `g.animate(frames.map(f=>({...f,composite:'add'})),options);</script>`, 1, 0, false},
		{"/opacity-replace", animated + `frames.push({opacity:.5,composite:'replace'});g.animate(frames,{...options,composite:'add'});</script>`, 1, 0, false},
		{"/frame-replace", animated + `frames[1].composite='replace';g.animate(frames,{...options,composite:'add'}).pause();</script>`, 1, 1, false},
		{"/animation-limit", css + "<svg>" + strings.Repeat(placed, 257) + "</svg>", 256, 256, true},
		{"/frame-limit", animated + `g.animate(Array.from({length:1025},()=>({opacity:.5})),options);g.animate(frames,options);</script>`, 2, 0, true},
		{"/ordinary", css + "<svg>" + placed + "</svg>", 0, 0, false},
	}
	pages := make(map[string]string)
	for _, tc := range tests {
		pages[tc.path] = tc.body
	}
	site := previewEvidenceSite(t, pages)
	for _, tc := range tests {
		var err error
		if tc.path == "/ordinary" {
			_, err = r.Navigate(t.Context(), site+tc.path)
		} else {
			_, err = r.NavigateWorkspacePreview(t.Context(), site+tc.path, nil)
		}
		if err != nil {
			t.Fatalf("navigate %s: %v", tc.path, err)
		}
		snap, err := r.Snapshot(t.Context())
		if err != nil || snap.Layout == nil {
			t.Fatalf("snapshot %s: %v", tc.path, err)
		}
		counts := snap.Layout.Animations
		if tc.path == "/ordinary" {
			if counts != nil {
				t.Error("ordinary page exposed animation details")
			}
			continue
		}
		raw, err := json.Marshal(counts)
		if err != nil || counts == nil || strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "rotate") {
			t.Fatalf("missing or unsafe animation evidence on %s", tc.path)
		}
		t.Logf("%s: %s", tc.path, raw)
		if counts.Running+counts.Paused+counts.Finished != tc.total || counts.SVGTransformOverlaps != tc.overlaps ||
			counts.Truncated != tc.truncated || strings.Contains(string(raw), `"svg_transform_overlaps"`) != (tc.overlaps > 0) {
			t.Errorf("unexpected %s animation counts: %s", tc.path, raw)
		}
	}
}

func TestAgentBrowserPreviewRealImageState(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	const sibling = `<img src='private-neighbor.svg'>`
	const inline = `<img src='data:image/svg+xml,%3Csvg%20xmlns=%22http://www.w3.org/2000/svg%22%20width=%224%22%20height=%223%22/%3E'>`
	tests := []struct{ path, body, want string }{
		{"/sibling", sibling, `{"scanned":1,"broken":1,"pending":0,"limited":false}`},
		{"/named", `<img name='images' src='private-neighbor.svg'>`, `{"scanned":1,"broken":1,"pending":0,"limited":false}`},
		{"/srcset", `<img srcset='private-neighbor.svg 1x'>`, `{"scanned":1,"broken":1,"pending":0,"limited":false}`},
		{"/inline", inline + `<img><img src=' '>`, `{"scanned":1,"broken":0,"pending":0,"limited":false}`},
		{"/lazy", strings.Replace(inline, "<img ", `<img loading='lazy' width='8' height='8' style='position:absolute;top:90000px' `, 1),
			`{"scanned":1,"broken":0,"pending":1,"limited":false}`},
		{"/many", strings.Repeat(inline, 64) + sibling, `{"scanned":64,"broken":0,"pending":0,"limited":true}`},
		{"/empty", `<img><img src=''>`, ""},
		{"/ordinary", sibling, ""},
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; img-src data: blob:; script-src 'unsafe-inline'; style-src 'unsafe-inline'; sandbox allow-scripts")
		for _, tc := range tests {
			if req.URL.Path != tc.path {
				continue
			}
			if tc.path == "/ordinary" {
				_, _ = io.WriteString(w, tc.body)
				return
			}
			_, _ = io.WriteString(w, `<!doctype html><style>html,body,iframe{display:block;margin:0;border:0;width:100%;height:100%}</style>
<body><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" onload="document.documentElement.dataset.preview='ready'"
srcdoc="<!doctype html>`+tc.body+`"></iframe>`)
			return
		}
		if strings.HasSuffix(req.URL.Path, ".svg") {
			t.Error("offline preview requested an image over the network")
		}
		http.NotFound(w, req)
	}))
	defer site.Close()
	for _, tc := range tests {
		var err error
		if tc.path == "/ordinary" {
			_, err = r.Navigate(t.Context(), site.URL+tc.path)
		} else {
			_, err = r.NavigateWorkspacePreview(t.Context(), site.URL+tc.path, nil)
		}
		if err != nil {
			t.Fatalf("navigate %s: %v", tc.path, err)
		}
		snap, err := r.Snapshot(t.Context())
		if err != nil || snap.Layout == nil {
			t.Fatalf("snapshot %s: %v", tc.path, err)
		}
		raw, err := json.Marshal(snap.Layout)
		var layout struct{ Images json.RawMessage }
		if err != nil || json.Unmarshal(raw, &layout) != nil || strings.Contains(string(raw), "private-") || strings.Contains(string(raw), "data:image") {
			t.Fatalf("unsafe image evidence for %s", tc.path)
		}
		t.Logf("%s images: %s", tc.path, layout.Images)
		if string(layout.Images) != tc.want {
			t.Errorf("unexpected image state for %s, want %s", tc.path, tc.want)
		}
	}
}

func TestAgentBrowserPreviewRealSVGParseHints(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	const invalid = `<g transform='rotate(20deg)'/>`
	const incomplete = `<path d='M917 0L2'/>`
	longPath := "M1 2" + strings.Repeat(" 3 4", 4200)
	pages := map[string]string{
		"/valid": `<linearGradient x2='1em' x1='90%' y2='var(--end)' y1='calc(25% + 1px)'/>
			<rect width='3rem' height='1cm' x='-2vw' y='.25' rx='2px'/>
			<g transform='translate(8 9) rotate(-30)'/><g transform=''/>
			<path d='M1e-3 4.5
				A5 4 0 0 1 12 10z'/><path d='M1-3C.2,.5 1 2 3 4'/>
			<path d='none'/><path d='var(--motion)'/><path d='M1 2L&quot;'/>
			<path d='   '/><path d='M1 2L' style='d:none'/>
			<path d='M1 2L'><animate attributeName='d' values='M0 1;M0 2'/></path>
			<unknown width='private-svg-value'/>`,
		"/known": `<linearGradient x2='75%'/><g transform='translate(1 2) rotate(-30)'/>
			<rect width='100%' height='100%'/><path d='M1 2L3 4Z'/>`,
		"/skipped": `<unknown width='private-svg-value'/><g transform='none'/>
			<rect x='calc(1px + 10%)' width='var(--width)'/><path d='none'/><path d='var(--motion)'/>
			<path d=' '/><path d='M1 2' style='d:none'/><path d='M1 2'><animate attributeName='d'/></path>`,
		"/paths-clean": strings.Repeat(`<path d='M1 2'/>`, 257),
		"/scan-clean":  `<rect width='10'/>` + strings.Repeat("<g/>", 1024),
		"/too-long":    "<rect width='" + strings.Repeat("1", 257) + "'/>",
		"/invalid":     `<linearGradient x2='0'/><linearGradient x2='private-svg-value'/>` + invalid + `<path d='M0 1Z'/>` + incomplete,
		"/later-path":  strings.Repeat(`<path d='M1 2'/>`, 123) + `<path d='M--9 25Q1 2 3 4'/>`,
		"/paths":       incomplete + strings.Repeat(`<path d='M1 2'/>`, 255) + incomplete,
		"/path-chars":  incomplete + "<path d='" + longPath + "'/><path d='" + longPath + "L'/>",
		"/many":        strings.Repeat(invalid, 9),
		"/scan":        strings.Repeat("<g/>", 300) + invalid + strings.Repeat("<g/>", 800) + invalid,
	}
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; sandbox allow-scripts")
		if req.URL.Path == "/ordinary" {
			_, _ = io.WriteString(w, "<svg>"+pages["/invalid"]+"</svg>")
			return
		}
		_, _ = io.WriteString(w, `<!doctype html><style>html,body,iframe{display:block;margin:0;border:0;width:100%;height:100%}</style>
<body><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" onload="document.documentElement.dataset.preview='ready'"
srcdoc="<!doctype html><svg>`+pages[req.URL.Path]+`</svg>"></iframe>`)
	}))
	defer site.Close()
	ctx := t.Context()
	for _, path := range []string{"/known", "/valid", "/skipped", "/empty", "/paths-clean", "/scan-clean", "/too-long",
		"/invalid", "/later-path", "/paths", "/path-chars", "/many", "/scan", "/ordinary"} {
		var err error
		if path == "/ordinary" {
			_, err = r.Navigate(ctx, site.URL+path)
		} else {
			_, err = r.NavigateWorkspacePreview(ctx, site.URL+path, nil)
		}
		if err != nil {
			t.Fatalf("navigate %s: %v", path, err)
		}
		snap, err := r.Snapshot(ctx)
		if err != nil || snap.Layout == nil {
			t.Fatalf("snapshot %s: %v", path, err)
		}
		hints := snap.Layout.SVGParse
		raw, err := json.Marshal(snap.Layout)
		if err != nil || strings.Contains(string(raw), "private-svg-value") || strings.Contains(string(raw), "rotate(20deg)") || strings.Contains(string(raw), "M917 0L2") {
			t.Fatalf("unsafe SVG evidence for %s: %v", path, err)
		}
		t.Logf("%s SVG hints: %+v", path, hints)
		switch path {
		case "/empty", "/skipped", "/ordinary":
			if hints != nil || strings.Contains(string(raw), "svg_parse") {
				t.Fatalf("unexpected SVG diagnostics on %s", path)
			}
		case "/valid":
			if hints == nil || hints.Parsed < 8 || hints.Truncated || hints.Unparsed == nil || len(hints.Unparsed) != 0 {
				t.Error("valid SVG lost parse coverage or gained hints")
			}
		case "/known", "/paths-clean", "/scan-clean", "/too-long":
			count := map[string]int{"/known": 5, "/paths-clean": 256, "/scan-clean": 1, "/too-long": 0}[path]
			if hints == nil || hints.Parsed != count || hints.Truncated != (path != "/known") ||
				!strings.Contains(string(raw), `"unparsed":[]`) || !strings.Contains(string(raw), `"parsed":`) {
				t.Errorf("incorrect clean SVG coverage for %s", path)
			}
		case "/invalid":
			if hints == nil || hints.Parsed != 2 || hints.Truncated || len(hints.Unparsed) != 3 ||
				hints.Unparsed[0] != (AgentBrowserSVGAttribute{Tag: "linearGradient", Ordinal: 2, Attribute: "x2"}) ||
				hints.Unparsed[1] != (AgentBrowserSVGAttribute{Tag: "g", Ordinal: 1, Attribute: "transform"}) ||
				hints.Unparsed[2] != (AgentBrowserSVGAttribute{Tag: "path", Ordinal: 2, Attribute: "d"}) {
				t.Fatal("wrong SVG attribute identities")
			}
		case "/later-path":
			if hints == nil || hints.Parsed != 123 || hints.Truncated || len(hints.Unparsed) != 1 ||
				hints.Unparsed[0] != (AgentBrowserSVGAttribute{Tag: "path", Ordinal: 124, Attribute: "d"}) {
				t.Fatal("missed a malformed coordinate in a large drawing")
			}
		case "/paths", "/path-chars":
			count := map[string]int{"/paths": 255, "/path-chars": 1}[path]
			if hints == nil || hints.Parsed != count || !hints.Truncated || len(hints.Unparsed) != 1 ||
				hints.Unparsed[0] != (AgentBrowserSVGAttribute{Tag: "path", Ordinal: 1, Attribute: "d"}) {
				t.Fatal("SVG path count or total length bound missing")
			}
		case "/many":
			if hints == nil || hints.Parsed != 0 || !hints.Truncated || len(hints.Unparsed) != 8 {
				t.Fatal("SVG result bound missing")
			}
		case "/scan":
			if hints == nil || !hints.Truncated || len(hints.Unparsed) != 1 || hints.Unparsed[0].Ordinal != 301 {
				t.Fatal("SVG scan is not independent and bounded")
			}
		}
	}
}

func TestAgentBrowserPreviewRealIsolatedFrame(t *testing.T) {
	r, _ := agentBrowserTestRuntime(t)
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'unsafe-inline'; style-src 'unsafe-inline'; sandbox allow-scripts")
		_, _ = io.WriteString(w, `<!doctype html><title>Preview</title><style>html,body,iframe{display:block;margin:0;border:0;width:100%;height:100%}</style>
<body><iframe sandbox="allow-scripts" referrerpolicy="no-referrer" onload="document.documentElement.dataset.preview='ready'"
srcdoc="<!doctype html><title>Isolated output</title><main style='width:600px'><button onclick='this.textContent=&quot;Verified&quot;'>Verify</button></main>"></iframe>`)
	}))
	defer site.Close()
	ctx := t.Context()
	viewport := AgentBrowserViewport{Width: 390, Height: 844}
	nav, err := r.NavigateWorkspacePreview(ctx, site.URL+"/test", &viewport)
	if err != nil || nav.Viewport == nil || *nav.Viewport != viewport {
		t.Fatalf("isolated preview navigation: %+v %v", nav, err)
	}
	snap, err := r.Snapshot(ctx)
	if err != nil || snap.Title != "Isolated output" || snap.Layout == nil || snap.Layout.SVGParse != nil || snap.Layout.Viewport != viewport || snap.Layout.ScrollWidth < 600 ||
		len(snap.Elements) != 1 || snap.Elements[0].Name != "Verify" {
		t.Fatalf("isolated child snapshot: %+v %v", snap, err)
	}
	if _, err := r.Click(ctx, snap.SnapshotID, snap.Elements[0].Ref); err != nil {
		t.Fatal(err)
	}
	if snap, err = r.Snapshot(ctx); err != nil || !strings.Contains(snap.Text, "Verified") {
		t.Fatalf("child did not receive browser input: %+v %v", snap, err)
	}
}
