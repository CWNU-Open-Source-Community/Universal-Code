//go:build windows

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/desktopbrowser"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
)

// Only model responses are scripted. Tools run through the real AgentRunner,
// durable gateway, command worker and native shared page, with no paid model.
type nativeBrowserToolProvider struct {
	vision    llm.VisionSupport
	requests  []llm.ChatRequest
	respond   func(context.Context, llm.ChatRequest, int) (*llm.ChatResponse, error)
	lastError error
}

func (*nativeBrowserToolProvider) Name() string { return "native-browser-tools" }
func (*nativeBrowserToolProvider) ListModels(context.Context) ([]llm.ModelInfo, error) {
	return []llm.ModelInfo{{ID: "model"}}, nil
}
func (*nativeBrowserToolProvider) SupportsTools(string) bool    { return true }
func (*nativeBrowserToolProvider) SupportsJSONMode(string) bool { return false }
func (p *nativeBrowserToolProvider) SupportsVision(string) bool {
	return p.vision == llm.VisionSupported
}
func (p *nativeBrowserToolProvider) DescribeVision(string) llm.VisionCapability {
	return llm.VisionCapability{State: p.vision, Source: "test_provider_metadata"}
}
func (p *nativeBrowserToolProvider) Chat(ctx context.Context, req llm.ChatRequest) (*llm.ChatResponse, error) {
	index := len(p.requests)
	p.requests = append(p.requests, req)
	response, err := p.respond(ctx, req, index)
	p.lastError = err
	return response, err
}
func (p *nativeBrowserToolProvider) StreamChat(ctx context.Context, req llm.ChatRequest) (<-chan llm.ChatChunk, error) {
	response, err := p.Chat(ctx, req)
	if err != nil {
		return nil, err
	}
	ch := make(chan llm.ChatChunk, 2)
	if response.Text != "" {
		ch <- llm.ChatChunk{Text: response.Text}
	}
	ch <- llm.FinalChatChunk(response)
	close(ch)
	return ch, nil
}

func nativeBrowserToolResult(req llm.ChatRequest, name string, out any) error {
	for i := len(req.Messages) - 1; i >= 0; i-- {
		for _, result := range req.Messages[i].ToolResults {
			var envelope struct {
				Tool   string `json:"tool"`
				Stdout string `json:"stdout"`
			}
			if json.Unmarshal([]byte(result.Content), &envelope) != nil || envelope.Tool != name {
				continue
			}
			if result.IsError {
				return fmt.Errorf("%s failed: %s", name, result.Content)
			}
			return decodeNativeToolResult([]byte(envelope.Stdout), out, req.Messages[:i])
		}
	}
	// Automatic segments carry earlier results in the model-visible evidence
	// envelope instead of repeating the previous native function-call exchange.
	for _, prefix := range []string{"Older native tool batches are represented by exact historical receipts;", "Completed tool segments of this exact accepted user input."} {
		for i := len(req.Messages) - 1; i >= 0; i-- {
			content := req.Messages[i].Content
			start := strings.Index(content, "\n{")
			if start < 0 {
				continue
			}
			var evidence struct {
				Content string `json:"content"`
			}
			if json.Unmarshal([]byte(content[start+1:]), &evidence) != nil || !strings.HasPrefix(evidence.Content, prefix) {
				continue
			}
			for _, line := range strings.Split(evidence.Content, "\n") {
				type receipt struct {
					Tool   string          `json:"tool"`
					Status string          `json:"status"`
					Result json.RawMessage `json:"result"`
				}
				var entry struct {
					receipt
					Calls []receipt `json:"calls"`
				}
				if json.Unmarshal([]byte(line), &entry) != nil {
					continue
				}
				for _, call := range append(entry.Calls, entry.receipt) {
					if call.Tool == name && call.Status == "completed" && len(call.Result) > 0 {
						return decodeNativeToolResult(call.Result, out, nil)
					}
				}
			}
		}
	}
	return fmt.Errorf("missing real %s result", name)
}

// The live model receives compact CSS boxes in larger snapshots. Expand the
// documented defaults for the same assertions used on durable observations.
func decodeNativeToolResult(raw []byte, out any, prior []llm.Message) error {
	if _, snapshot := out.(*browserruntime.AgentBrowserSnapshot); !snapshot ||
		!bytes.Contains(raw, []byte(`"box_format"`)) && !bytes.Contains(raw, []byte(`"nodes_from"`)) {
		return json.Unmarshal(raw, out)
	}
	var snapshot map[string]any
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	if err := decoder.Decode(&snapshot); err != nil {
		return err
	}
	layout, _ := snapshot["layout"].(map[string]any)
	nodes, _ := layout["nodes"].([]any)
	defaults, _ := layout["node_defaults"].(map[string]any)
	if source, ok := layout["nodes_from"].(map[string]any); ok {
		id, _ := source["snapshot_id"].(string)
		base := nativeBrowserLayoutBase(prior, snapshot, id)
		if base == nil {
			return errors.New("missing same-document layout base in this request")
		}
		baseLayout := base["layout"].(map[string]any)
		baseNodes, _ := baseLayout["nodes"].([]any)
		if defaults == nil {
			defaults, _ = baseLayout["node_defaults"].(map[string]any)
		}
		if from := snapshot["text_from"]; from != nil {
			if from != id || base["text"] == nil || snapshot["text"] != nil {
				return errors.New("invalid compact browser text reference")
			}
			snapshot["text"] = base["text"]
		}
		if from := layout["coverage_from"]; from != nil {
			if from != id || baseLayout["coverage"] == nil || layout["coverage"] != nil {
				return errors.New("invalid compact browser coverage reference")
			}
			layout["coverage"] = baseLayout["coverage"]
		}
		for i, rawNode := range nodes {
			if ref, ok := rawNode.(json.Number); ok {
				index, err := ref.Int64()
				if err != nil || index != int64(i) || i >= len(baseNodes) {
					return errors.New("invalid compact browser node index")
				}
				nodes[i] = baseNodes[i]
			}
		}
	}
	for _, rawNode := range nodes {
		node, _ := rawNode.(map[string]any)
		if node == nil {
			return errors.New("invalid compact browser node")
		}
		for key, value := range defaults {
			if _, exists := node[key]; !exists {
				node[key] = value
			}
		}
		if node["visible_rect"] == nil {
			node["visible_rect"] = node["rect"]
		}
		for _, field := range []string{"rect", "visible_rect"} {
			box, ok := node[field].([]any)
			if !ok || len(box) != 4 {
				return errors.New("invalid compact browser box")
			}
			node[field] = map[string]any{"x": box[0], "y": box[1], "width": box[2], "height": box[3]}
		}
	}
	expanded, err := json.Marshal(snapshot)
	if err != nil {
		return err
	}
	return json.Unmarshal(expanded, out)
}

// Only a full observation in this request can supply explicitly shared
// fields. Action refs and animation state always come from the latest result.
func nativeBrowserLayoutBase(prior []llm.Message, current map[string]any, id string) map[string]any {
	for _, message := range prior {
		for _, result := range message.ToolResults {
			var env struct{ Tool, Stdout string }
			if result.IsError || json.Unmarshal([]byte(result.Content), &env) != nil || env.Tool != "browser_snapshot" {
				continue
			}
			var snapshot map[string]any
			decoder := json.NewDecoder(strings.NewReader(env.Stdout))
			decoder.UseNumber()
			if decoder.Decode(&snapshot) != nil || id == "" || snapshot["snapshot_id"] != id ||
				snapshot["document_epoch"] != current["document_epoch"] || snapshot["session_id"] != current["session_id"] ||
				snapshot["canonical_url"] != current["canonical_url"] || snapshot["truncated"] != false {
				continue
			}
			layout, _ := snapshot["layout"].(map[string]any)
			if layout["box_format"] != nil && layout["nodes_from"] == nil && layout["coverage_from"] == nil && snapshot["text_from"] == nil {
				return snapshot
			}
		}
	}
	return nil
}

func TestNativeBrowserSnapshotDeltaRestoresExplicitFields(t *testing.T) {
	const base = `{"session_id":"session","canonical_url":"http://localhost/preview","document_epoch":3,"snapshot_id":"first","truncated":false,"untrusted_evidence":true,
"text":"Shared page text","elements":[{"ref":"old"}],"layout":{"box_format":"[x,y,width,height] in CSS px. Omitted visible_rect equals rect.",
"node_defaults":{"white_space":"normal","overflow_x":"visible"},"coverage":"Shared scope","animations":{"running":1},"truncated":true,
"nodes":[{"tag":"svg","rect":[0,2.5,300,100]},{"tag":"button","focused":true,"rect":[0,110,80,32]}]}}`
	const delta = `{"session_id":"session","canonical_url":"http://localhost/preview","document_epoch":3,"snapshot_id":"second","truncated":false,"untrusted_evidence":true,
"text_from":"first","elements":[{"ref":"new"}],"layout":{"nodes_from":{"snapshot_id":"first"},"coverage_from":"first",
"animations":{"running":0,"paused":1},"truncated":true,"nodes":[0,{"tag":"button","rect":[0,120,80,32],"visible_rect":[0,120,80,20],"white_space":"nowrap"}]}}`
	message := func(raw string) llm.Message {
		envelope, err := json.Marshal(map[string]string{"tool": "browser_snapshot", "status": "completed", "stdout": raw})
		if err != nil {
			t.Fatal(err)
		}
		return llm.Message{Role: "user", ToolResults: []llm.ToolResult{{Content: string(envelope)}}}
	}
	read := func(first, second string) (browserruntime.AgentBrowserSnapshot, error) {
		request := llm.ChatRequest{Messages: []llm.Message{message(first), message(second)}}
		var snap browserruntime.AgentBrowserSnapshot
		err := nativeBrowserToolResult(request, "browser_snapshot", &snap)
		return snap, err
	}
	snap, err := read(base, delta)
	if err != nil || snap.SnapshotID != "second" || snap.Text != "Shared page text" || snap.Layout == nil ||
		snap.Layout.Coverage != "Shared scope" || !snap.Layout.Truncated || len(snap.Layout.Nodes) != 2 {
		t.Fatalf("missing base layout or repeated fields: %+v %v", snap, err)
	}
	a, b := snap.Layout.Nodes[0], snap.Layout.Nodes[1]
	if a.Rect.Y != 2.5 || a.VisibleRect != a.Rect || a.WhiteSpace != "normal" || b.WhiteSpace != "nowrap" ||
		b.OverflowX != "visible" || b.Focused || b.Rect.Y != 120 || b.VisibleRect.Height != 20 ||
		len(snap.Elements) != 1 || snap.Elements[0].Ref != "new" || snap.Layout.Animations == nil ||
		snap.Layout.Animations.Running != 0 || snap.Layout.Animations.Paused != 1 {
		t.Fatalf("stale action, focus, animation or geometry: %+v", snap.Layout)
	}
	changed := strings.NewReplacer(`"text_from":"first"`, `"text":"Updated"`, `"coverage_from":"first"`, `"coverage":"Changed"`).Replace(delta)
	if snap, err := read(base, changed); err != nil || snap.Text != "Updated" || snap.Layout == nil || snap.Layout.Coverage != "Changed" {
		t.Fatal("overwrote current snapshot data", err)
	}
	for _, invalid := range []string{
		"{}", strings.Replace(base, `"session"`, `"other"`, 1), strings.Replace(base, "/preview", "/other", 1),
		strings.Replace(base, `"document_epoch":3`, `"document_epoch":4`, 1), strings.Replace(base, `"truncated":false`, `"truncated":true`, 1),
	} {
		if _, err := read(invalid, delta); err == nil {
			t.Fatal("used a missing, different or truncated base")
		}
	}
	for _, field := range []string{"text_from", "coverage_from"} {
		if _, err := read(base, strings.Replace(delta, `"`+field+`":"first"`, `"`+field+`":"other"`, 1)); err == nil {
			t.Fatalf("accepted mismatched %s", field)
		}
	}
}

// The provider uses the public command-string contract and host facts actually
// supplied to the model. It must not receive a hidden executable path or fill
// the low-level process launch contract on the model's behalf.
func nativeBrowserModelCommandEnvironment(req llm.ChatRequest) error {
	for _, message := range req.Messages {
		if message.Role != "system" {
			continue
		}
		start := strings.Index(message.Content, "\n{")
		if start < 0 {
			continue
		}
		var exposure struct {
			Version     string `json:"version"`
			Environment struct {
				OS          string `json:"os"`
				Shell       string `json:"preferred_shell_profile"`
				Executables []struct {
					Name string `json:"name"`
					Path string `json:"executable"`
				} `json:"process_executables"`
			} `json:"command_environment"`
		}
		if json.Unmarshal([]byte(message.Content[start+1:]), &exposure) != nil || exposure.Version != "root_tool_exposure.v1" {
			continue
		}
		if exposure.Environment.OS != "windows" || exposure.Environment.Shell != "powershell" {
			return errors.New("actual model request omitted the default Windows shell")
		}
		for _, executable := range exposure.Environment.Executables {
			if executable.Name == "node" && filepath.IsAbs(executable.Path) {
				return nil
			}
		}
	}
	return errors.New("actual model request omitted the available Node runtime")
}

func nativeToolBrowserOptions(home string, ui *sharedBrowserNativeUI) SharedBrowserOptions {
	return SharedBrowserOptions{HomePath: home, CreateHost: func(ctx context.Context, profile string, onEvent func(desktopbrowser.Event)) (*desktopbrowser.Host, error) {
		return desktopbrowser.NewHost(ctx, desktopbrowser.HostOptions{ParentHWND: ui.hwnd, Dispatcher: ui.dispatcher, UserDataDir: profile, OnEvent: onEvent})
	}}
}

func cleanupNativeToolProfile(t *testing.T, home string) {
	t.Helper()
	// WebView2 releases metrics files asynchronously after Close. This
	// test owns only this exact TempDir subtree, never a user profile.
	profileRoot := filepath.Join(home, "shared-browser")
	if !filepath.IsAbs(profileRoot) || filepath.Dir(profileRoot) != filepath.Clean(home) {
		t.Error("invalid isolated profile cleanup root")
		return
	}
	for deadline := time.Now().Add(10 * time.Second); ; {
		if err := os.RemoveAll(profileRoot); err == nil {
			return
		} else if time.Now().After(deadline) {
			t.Errorf("isolated profile cleanup: %v", err)
			return
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func nativeToolPage(t *testing.T, ctx context.Context, shared *SharedBrowserService, workspaceID, runID string) desktopbrowser.Page {
	t.Helper()
	view, err := shared.Open(ctx, SharedBrowserOpenRequest{WorkspaceID: workspaceID, RunID: runID})
	if err != nil {
		t.Fatal(err)
	}
	session, err := shared.session(view.SessionID)
	if err != nil {
		t.Fatal(err)
	}
	page, ok := session.host.Tab(view.ActiveTabID)
	if !ok {
		t.Fatal("host created no native tab")
	}
	// Neither root nor child is shown, including during navigation/input.
	if err := page.SetSurface(ctx, desktopbrowser.Bounds{Width: 800, Height: 600}, false); err != nil {
		t.Fatal(err)
	}
	return page
}

func TestAgentToolsPreviewStaticFilesInNativeSharedBrowser(t *testing.T) {
	if os.Getenv("UC_NATIVE_BROWSER_PROBE") != "1" {
		t.Skip("set UC_NATIVE_BROWSER_PROBE=1 for hidden native tool integration")
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	ui := startSharedBrowserNativeUI(t)
	home, root := t.TempDir(), t.TempDir()
	files := []struct{ name, body string }{
		{"index.html", `<!doctype html><title>Workspace output</title><style>
body{background:#13579b;min-height:1750px}
#mobile{display:none}@media (max-width:400px){#mobile{display:block}}
@keyframes travel{to{transform:translateX(45px)}}
#moving{animation:travel 1s linear infinite alternate;width:35px}
#toggle{position:absolute;left:30px;top:710px;width:100px;height:58px;background:#ed1212}
#below{position:absolute;top:1100px}
</style><h1 id="heading">Static HTML</h1><span id="mobile">Small layout</span>
<span id="size"></span><script>document.getElementById('size').textContent=innerWidth+'x'+innerHeight</script>
<input aria-label="Test name" oninput="document.querySelector('output').textContent='Typed '+this.value"><button onclick="document.querySelector('output').textContent='Clicked '+document.querySelector('input').value">Check name</button>
<output>Waiting</output><div id="moving">Track</div>
<button id="toggle" onclick="const pause=this.textContent==='Pause';document.getElementById('moving').style.animationPlayState=pause?'paused':'running';this.textContent=pause?'Resume':'Pause'">Pause</button>
<p id="below">Scrolled into view</p>
<svg style="display:none"><defs><linearGradient x2="75%"/><linearGradient x2="private-svg-length"/></defs>
<g transform="translate(12 8)"><g transform="rotate(20deg)"/></g></svg>`},
		{"figure.svg", `<svg xmlns="http://www.w3.org/2000/svg" title="Layer drawing"><g id="panel"><rect width="100%" height="100%" fill="#9b5713"/></g></svg>`},
	}
	for _, file := range files {
		if err := os.WriteFile(filepath.Join(root, file.name), []byte(file.body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	caps := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
	shared := nativeToolBrowserOptions(home, ui)
	plane, err := OpenControlPlane(ControlPlaneConfig{
		DatabasePath: filepath.Join(home, "static.db"), HomePath: home, CredentialStore: credential.NewMemoryStore(),
		ReadToken: desktopControlPlaneTestToken, ControlToken: desktopControlPlaneControlToken,
		RunControlEnabled: true, RunExecutionEnabled: true, ExecutionPermissionControlEnabled: true,
		ExecutionPermissionCapabilities: caps, SharedBrowser: &shared, AppVersion: "native-static-preview",
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := plane.Close(); err != nil {
			t.Error(err)
		}
		cleanupNativeToolProfile(t, home)
	})
	workspace, err := plane.RegisterWorkspaceDirectory(ctx, root)
	if err != nil {
		t.Fatal(err)
	}
	st := plane.stateStore
	_, run, err := application.NewRunService(st).Create(ctx, application.CreateRunRequest{
		Goal: "Preview standalone HTML and SVG", Profile: "code", Surface: "code", Phase: "deliver",
		WorkspaceID: workspace.ID, ModelRoute: "native-browser-tools/model", Interactive: true,
		Budget: domain.Budget{MaxTurns: 3, MaxToolCalls: 32},
	})
	if err != nil {
		t.Fatal(err)
	}
	thread, err := st.GetThreadByRun(ctx, run.ID)
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.GetRunExecutionPermission(ctx, run.ID)
	if err != nil || before.Mode != domain.RunExecutionPermissionAsk || plane.FullCDPSessionControlEnabled() {
		t.Fatalf("test requires default Ask permissions without Full CDP, got %s: %v", before.Mode, err)
	}
	page := nativeToolPage(t, ctx, plane.sharedBrowser, workspace.ID, run.ID)
	provider := &nativeBrowserToolProvider{vision: llm.VisionSupported}
	narrow := browserruntime.AgentBrowserViewport{Width: 390, Height: 844}
	wide := browserruntime.AgentBrowserViewport{Width: 1440, Height: 950}
	provider.respond = func(_ context.Context, req llm.ChatRequest, step int) (*llm.ChatResponse, error) {
		response := &llm.ChatResponse{Provider: provider.Name(), Model: "model", Usage: llm.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}}
		add := func(name, args string) {
			response.ToolCalls = append(response.ToolCalls, llm.ToolCall{ID: fmt.Sprintf("static-%d-%d", step, len(response.ToolCalls)), Name: name, Arguments: json.RawMessage(args)})
		}
		navigate := func(name string, size browserruntime.AgentBrowserViewport) {
			args := map[string]any{"version": "browser_navigate.v2", "workspace_path": name}
			if size.Width != 0 {
				args["viewport"] = size
			}
			raw, _ := json.Marshal(args)
			add("browser_navigate", string(raw))
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
			add("browser_screenshot", `{"version":"browser_screenshot.v2"}`)
		}
		var snap browserruntime.AgentBrowserSnapshot
		if step > 0 {
			if err := nativeBrowserToolResult(req, "browser_snapshot", &snap); err != nil {
				return nil, err
			}
			if snap.Layout == nil {
				return nil, errors.New("missing workspace preview layout")
			}
		}
		switch step {
		case 0:
			add("browser_status", `{"version":"browser_status.v2"}`)
			navigate(files[0].name, narrow)
		case 1:
			var status application.AgentBrowserView
			if err := nativeBrowserToolResult(req, "browser_status", &status); err != nil {
				return nil, err
			}
			if !status.Capabilities.Available || !status.Capabilities.WorkspacePreview || status.Capabilities.ViewportMode != browserruntime.AgentBrowserSharedViewport {
				return nil, fmt.Errorf("static preview omitted from native status: %+v", status.Capabilities)
			}
			if err := verifyNativeStaticPreview(t, req, root, page.State().URL, files[0].name, narrow); err != nil {
				return nil, err
			}
			heading := false
			for _, node := range snap.Layout.Nodes {
				heading = heading || (node.ID == "heading" && node.RenderedText == "Static HTML" && node.VisibleRect.Width > 0)
			}
			if snap.Title != "Workspace output" || !strings.Contains(snap.Text, "Static HTML") || !heading || len(snap.Elements) != 3 {
				return nil, fmt.Errorf("preview inner document unavailable: title=%q heading=%t elements=%d", snap.Title, heading, len(snap.Elements))
			}
			if !strings.Contains(snap.Text, "Small layout") || !strings.Contains(snap.Text, "390x844") || snap.Layout.ScrollHeight < 1700 ||
				snap.Layout.ScrollWidth > snap.Layout.ClientWidth || snap.Layout.Animations == nil || snap.Layout.Animations.Running != 1 {
				return nil, fmt.Errorf("initial CSS layout or animation mismatch: %q %+v", snap.Text, snap.Layout.Animations)
			}
			hints := snap.Layout.SVGParse
			if hints == nil || hints.Parsed != 2 || hints.Truncated || len(hints.Unparsed) != 2 ||
				hints.Unparsed[0] != (browserruntime.AgentBrowserSVGAttribute{Tag: "linearGradient", Ordinal: 2, Attribute: "x2"}) ||
				hints.Unparsed[1] != (browserruntime.AgentBrowserSVGAttribute{Tag: "g", Ordinal: 2, Attribute: "transform"}) {
				return nil, fmt.Errorf("unexpected native SVG parse hints: %+v", hints)
			}
			t.Logf("preview SVG parse hints: %+v", hints)
			// Neither interpreting the Run as a service nor replaying the bare
			// address may navigate away from the existing one-use document.
			add("browser_navigate", fmt.Sprintf(`{"version":"browser_navigate.v2","url":%q,"service_job_id":%q}`, snap.CanonicalURL, run.ID))
			add("browser_status", `{"version":"browser_status.v2"}`)
			add("browser_navigate", fmt.Sprintf(`{"version":"browser_navigate.v2","url":%q}`, snap.CanonicalURL))
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
		case 2:
			rejections := 0
			for _, message := range req.Messages {
				for _, result := range message.ToolResults {
					if result.IsError && strings.Contains(result.Content, "browser_preview_url_expired") && strings.Contains(result.Content, "workspace_path") {
						rejections++
					}
				}
			}
			if rejections != 2 {
				return nil, fmt.Errorf("expected two actionable preview replay refusals, got %d", rejections)
			}
			add("browser_type", fmt.Sprintf(`{"version":"browser_type.v2","snapshot_id":%q,"target":{"name":"Test name","role":"textbox"},"value":"Ada","mode":"append"}`, snap.SnapshotID))
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
		case 3:
			var typed browserruntime.AgentBrowserInteraction
			if err := nativeBrowserToolResult(req, "browser_type", &typed); err != nil {
				return nil, err
			}
			if !typed.Dispatched || !strings.Contains(snap.Text, "Typed Ada") {
				return nil, errors.New("inner preview did not receive typed text")
			}
			add("browser_click", fmt.Sprintf(`{"version":"browser_click.v2","snapshot_id":%q,"target":{"name":"Check name","role":"button"}}`, snap.SnapshotID))
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
		case 4:
			var clicked browserruntime.AgentBrowserInteraction
			if err := nativeBrowserToolResult(req, "browser_click", &clicked); err != nil {
				return nil, err
			}
			if !clicked.Dispatched || !strings.Contains(snap.Text, "Clicked Ada") {
				return nil, errors.New("inner preview did not receive click")
			}
			add("browser_click", fmt.Sprintf(`{"version":"browser_click.v2","point":{"x":50,"y":730,"document_epoch":%d,"viewport":{"width":390,"height":844}}}`, snap.DocumentEpoch))
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
		case 5:
			t.Logf("after coordinate click: animations=%+v", snap.Layout.Animations)
			if !strings.Contains(snap.Text, "Resume") || snap.Layout.Animations == nil || snap.Layout.Animations.Paused != 1 || snap.Layout.Animations.Running != 0 {
				return nil, fmt.Errorf("coordinate click missed the animation: %q %+v", snap.Text, snap.Layout.Animations)
			}
			add("browser_click", fmt.Sprintf(`{"version":"browser_click.v2","snapshot_id":%q,"target":{"name":"Resume","role":"button"}}`, snap.SnapshotID))
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
		case 6:
			t.Logf("after reference click: animations=%+v", snap.Layout.Animations)
			if !strings.Contains(snap.Text, "Pause") || snap.Layout.Animations == nil || snap.Layout.Animations.Running != 1 || snap.Layout.Animations.Paused != 0 {
				return nil, fmt.Errorf("reference click missed the animation: %q %+v", snap.Text, snap.Layout.Animations)
			}
			add("browser_scroll", `{"version":"browser_scroll.v2","delta_x":0,"delta_y":600}`)
			add("browser_snapshot", `{"version":"browser_snapshot.v2"}`)
		case 7:
			visible := false
			for _, node := range snap.Layout.Nodes {
				visible = visible || (node.ID == "below" && node.VisibleRect.Height > 0)
			}
			if !visible || snap.Layout.Viewport != narrow {
				return nil, errors.New("native wheel missed the fixed-size child")
			}
			navigate(files[1].name, wide)
		case 8:
			if err := verifyNativeStaticPreview(t, req, root, page.State().URL, files[1].name, wide); err != nil {
				return nil, err
			}
			if len(snap.Layout.Nodes) != 1 || snap.Layout.Nodes[0].Tag != "svg" || snap.Layout.Nodes[0].Name != "Layer drawing" || snap.Layout.Nodes[0].VisibleRect.Width <= 0 {
				return nil, errors.New("SVG layout unavailable")
			}
			if hints := snap.Layout.SVGParse; hints == nil || hints.Parsed != 2 || hints.Truncated || hints.Unparsed == nil || len(hints.Unparsed) != 0 {
				return nil, fmt.Errorf("static SVG did not report both parsed dimensions: %+v", hints)
			}
			groups := snap.Layout.SVGGroups
			if groups == nil || groups.Truncated || len(groups.Boxes) != 1 || groups.Boxes[0].ID != "panel" ||
				groups.Boxes[0].Rect != [4]float64{0, 0, float64(wide.Width), float64(wide.Height)} {
				return nil, fmt.Errorf("SVG group did not use the inner CSS viewport: %+v", groups)
			}
			if snap.Layout.Animations == nil || *snap.Layout.Animations != (browserruntime.AgentBrowserAnimationState{}) {
				return nil, errors.New("static SVG did not report zero animations")
			}
			navigate(files[1].name, browserruntime.AgentBrowserViewport{})
		case 9:
			if err := verifyNativeStaticPreview(t, req, root, page.State().URL, files[1].name, browserruntime.AgentBrowserViewport{}); err != nil {
				return nil, err
			}
			if snap.Layout.Viewport == narrow || snap.Layout.Viewport == wide {
				return nil, errors.New("omitting viewport kept the previous layout size")
			}
			response.Text = `{"version":"root_lifecycle.v1","action":"wait","message":"HTML and SVG verified","reason":"test completed"}`
		default:
			return nil, fmt.Errorf("unexpected extra static preview request %d", step)
		}
		return response, nil
	}
	ref := llm.ModelRef{Provider: provider.Name(), Model: "model"}
	router := llm.NewRouter(ref)
	router.RegisterProvider(provider)
	window := llm.DefaultContextWindow()
	window.WindowTokens, window.Source = 64*1024, "native_static_fixture"
	if err := router.SetContextWindow(ref, window); err != nil {
		t.Fatal(err)
	}
	// Exercise the desktop's real preview resolver and browser. The model is
	// scripted, and this execution handoff has no command runtime installed.
	execution := application.NewRunExecutionHandoffWithRuntime(st, router, plane.policyChecker, application.RunRuntimeDependencies{ExecutionCapabilities: caps, AgentBrowser: plane.agentBrowser})
	turns := application.NewThreadTurnServiceWithExecutionCapabilities(st, application.NewRunLifecycleControlService(st), execution, caps)
	result, err := turns.Execute(ctx, application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: thread.ID, Content: "Preview both workspace files in the shared browser", OperationKey: "native-static-preview", RequestedBy: "operator"})
	if err != nil || !result.ToolCalled || len(provider.requests) != 10 || provider.lastError != nil {
		t.Fatalf("static preview requests=%d: %v, scripted provider: %v", len(provider.requests), err, provider.lastError)
	}
	if after, err := st.GetRunExecutionPermission(ctx, run.ID); err != nil || after.ID != before.ID || after.Mode != before.Mode {
		t.Fatalf("preview changed execution permission: %s %v", after.Mode, err)
	}
	if jobs, err := st.ListCommandRuntimeJobs(ctx, runner.CommandRuntimeListFilter{RunID: run.ID}); err != nil || len(jobs) != 0 {
		t.Fatalf("static preview created command jobs: %d %v", len(jobs), err)
	}
}

func verifyNativeStaticPreview(t *testing.T, req llm.ChatRequest, root, nativeURL, name string, requested browserruntime.AgentBrowserViewport) error {
	t.Helper()
	var nav browserruntime.AgentBrowserNavigation
	var snap browserruntime.AgentBrowserSnapshot
	var shot struct {
		browserruntime.AgentBrowserScreenshot
		Artifact string `json:"artifact_locator"`
	}
	for tool, result := range map[string]any{"browser_navigate": &nav, "browser_snapshot": &snap, "browser_screenshot": &shot} {
		if err := nativeBrowserToolResult(req, tool, result); err != nil {
			return err
		}
	}
	mode := browserruntime.AgentBrowserSharedViewport
	if requested.Width != 0 {
		mode = browserruntime.AgentBrowserPreviewViewport
	}
	if !browserruntime.IsWorkspacePreviewURL(nativeURL) || nav.CanonicalURL != nativeURL || snap.CanonicalURL != nativeURL || shot.CanonicalURL != nativeURL ||
		nav.ViewportMode != mode || nav.Viewport == nil || snap.Layout == nil || shot.Viewport == nil ||
		*nav.Viewport != snap.Layout.Viewport || *shot.Viewport != *nav.Viewport || (requested.Width != 0 && *nav.Viewport != requested) {
		return errors.New("navigation, snapshot or screenshot did not use the current native page and viewport")
	}
	relative, ok := strings.CutPrefix(shot.Artifact, "workspace:///")
	if !ok || !filepath.IsLocal(relative) {
		return errors.New("missing local screenshot artifact")
	}
	pixels, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(relative)))
	if err != nil {
		return err
	}
	image, err := png.Decode(bytes.NewReader(pixels))
	if err != nil {
		return err
	}
	if shot.ImageWidth != image.Bounds().Dx() || shot.ImageHeight != image.Bounds().Dy() ||
		math.Abs(float64(shot.ImageWidth*shot.Viewport.Height-shot.ImageHeight*shot.Viewport.Width)) > 2*float64(max(shot.Viewport.Width, shot.Viewport.Height)) {
		return fmt.Errorf("screenshot includes shell margins: %dx%d for %+v", shot.ImageWidth, shot.ImageHeight, shot.Viewport)
	}
	if name == "index.html" {
		red, green, blue, _ := image.At(50*shot.ImageWidth/390, 730*shot.ImageHeight/844).RGBA()
		if red <= green || red <= blue {
			return errors.New("scaled PNG coordinates missed the red pause button")
		}
	}
	t.Logf("%s: viewport=%dx%d CSS, screenshot=%dx%d pixels", nav.ViewportMode, nav.Viewport.Width, nav.Viewport.Height, shot.ImageWidth, shot.ImageHeight)
	// The outer document is white. Blue HTML followed by a red SVG proves
	// that the sandboxed child rendered and we did not capture a stale frame.
	red, green, blue, alpha := image.At(image.Bounds().Dx()/2, image.Bounds().Dy()/2).RGBA()
	if alpha != 0xffff || (name == "index.html" && !(red < green && green < blue)) || (name == "figure.svg" && !(blue < green && green < red)) {
		return fmt.Errorf("unexpected rendered center pixel: %x %x %x %x", red, green, blue, alpha)
	}
	for _, message := range req.Messages {
		for _, attachment := range message.Images {
			if bytes.Equal(attachment.Data, pixels) {
				return nil
			}
		}
	}
	return errors.New("the vision request did not receive the rendered pixels")
}

func TestAgentToolsPreviewWorkspaceInNativeSharedBrowser(t *testing.T) {
	if os.Getenv("UC_NATIVE_BROWSER_PROBE") != "1" {
		t.Skip("set UC_NATIVE_BROWSER_PROBE=1 for hidden native tool integration")
	}
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("Node.js is required for the real command-owned local preview")
	}
	for _, vision := range []llm.VisionSupport{llm.VisionSupported, llm.VisionUnsupported} {
		t.Run(string(vision), func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 50*time.Second)
			defer cancel()
			ui := startSharedBrowserNativeUI(t)
			home := t.TempDir()
			root := filepath.Join(home, "workspace")
			if err := os.Mkdir(root, 0700); err != nil {
				t.Fatal(err)
			}
			html := `<!doctype html><title>Agent tool preview</title><style>body{background:#9b5713}</style><h1>Workspace preview</h1><button onclick="document.querySelector('output').textContent='Clicked by agent';document.body.style.background='#13579b'">Verify preview</button><output>Not clicked</output>`
			if err := os.WriteFile(filepath.Join(root, "index.html"), []byte(html), 0600); err != nil {
				t.Fatal(err)
			}
			server := `const http=require('node:http'),fs=require('node:fs');const s=http.createServer((q,r)=>{r.setHeader('Content-Type','text/html');r.end(fs.readFileSync('index.html'))});s.listen(0,'127.0.0.1',()=>console.log('http://127.0.0.1:'+s.address().port+'/'));`
			if err := os.WriteFile(filepath.Join(root, "server.cjs"), []byte(server), 0600); err != nil {
				t.Fatal(err)
			}
			st, err := store.Open(filepath.Join(home, "tools.db"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = st.Close() })
			// Match Windows OpenControlPlane startup, without a user network toggle.
			if err := st.EnableDesktopBrowserDefaults(ctx); err != nil {
				t.Fatal(err)
			}
			if err := st.SaveWorkspace(ctx, store.WorkspaceRecord{ID: "native-tool-workspace", Name: "Native tool workspace", RootPath: root, CreatedAt: time.Now().UTC()}); err != nil {
				t.Fatal(err)
			}
			runs := application.NewRunService(st)
			_, run, err := runs.Create(ctx, application.CreateRunRequest{Goal: "Preview a local HTML file using actual Agent tools", Profile: "code", Surface: "code", Phase: "deliver", WorkspaceID: "native-tool-workspace", ModelRoute: "native-browser-tools/model", Interactive: true, Budget: domain.Budget{MaxTurns: 3, MaxToolCalls: 12}})
			if err != nil {
				t.Fatal(err)
			}
			caps := domain.ExecutionPermissionRuntimeCapabilities{OperatorApprovalEnabled: true, DangerFullAccessEnabled: true, RuntimeAuthority: domain.NewExecutionPermissionRuntimeAuthority()}
			thread, err := st.GetThreadByRun(ctx, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			if run.Config.BrowserNetworkAccess != domain.BrowserNetworkInternet || run.Config.BrowserNetworkRevision != 1 {
				t.Fatalf("ordinary chat browser default=%+v", run.Config)
			}
			if _, err := application.NewThreadExecutionPermissionService(st, caps).Change(ctx, application.ChangeThreadExecutionPermissionRequest{ThreadID: thread.ID, Mode: "full", OperationKey: "native-tool-full-permission", RequestedBy: "test_operator", Reason: "Run the isolated local preview and browser tools", ConfirmFull: true}); err != nil {
				t.Fatal(err)
			}
			shared, err := newSharedBrowserService(st, nativeToolBrowserOptions(home, ui))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				if err := shared.Close(cleanup); err != nil {
					t.Error(err)
				}
				cleanupNativeToolProfile(t, home)
			})
			page := nativeToolPage(t, ctx, shared, "native-tool-workspace", run.ID)
			manager, err := runner.NewPlatformCommandRuntimeManager(st, idgen.New("native-preview-command-owner"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				if err := manager.Shutdown(cleanup); err != nil {
					t.Error(err)
				}
			})
			commands, err := application.NewCommandRuntimeService(st, manager, caps)
			if err != nil {
				t.Fatal(err)
			}
			browser := application.NewAgentBrowserService(st, application.AgentBrowserOptions{HomePath: home, Capabilities: caps, SharedPage: shared.attachPage, ServiceReadiness: commands, SessionLifetime: 45 * time.Second})
			t.Cleanup(func() {
				cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
				defer stop()
				if err := browser.Shutdown(cleanup); err != nil {
					t.Error(err)
				}
			})
			provider := &nativeBrowserToolProvider{vision: vision}
			var artifactPath string
			var serviceJobID string
			workflowStep, boundaries, compactions, screenshotRequestIndex := 0, 0, 0, -1
			provider.respond = func(callCtx context.Context, req llm.ChatRequest, index int) (*llm.ChatResponse, error) {
				response := &llm.ChatResponse{Provider: provider.Name(), Model: "model", Usage: llm.Usage{InputTokens: 2, OutputTokens: 2, TotalTokens: 4}}
				if req.Metadata["purpose"] == "context_compaction" {
					compactions++
					response.Text = "The accepted task is to preview workspace HTML. A local server is running, its page was opened, and its button was clicked. Continue the remaining screenshot and page verification without restarting completed work."
					return response, nil
				}
				if len(req.Tools) == 0 {
					for _, message := range req.Messages {
						if strings.Contains(message.Content, "This is a scheduling boundary") {
							boundaries++
							response.Text = `{"version":"root_lifecycle.v1","action":"continue","message":"Capture and verify the page after the click"}`
							return response, nil
						}
					}
					return nil, errors.New("tools disappeared without an explicit scheduling boundary")
				}
				add := func(name string, args any) {
					raw, err := json.Marshal(args)
					if err != nil {
						t.Fatal(err)
					}
					response.ToolCalls = append(response.ToolCalls, llm.ToolCall{ID: fmt.Sprintf("native-tool-%d-%d", index, len(response.ToolCalls)), Name: name, Arguments: raw})
				}
				step := workflowStep
				workflowStep++
				switch step {
				case 0:
					for _, name := range []string{"workspace_read", "command_runtime", "browser_navigate", "browser_snapshot", "browser_click", "browser_screenshot"} {
						found := false
						for _, tool := range req.Tools {
							found = found || tool.Name == name
						}
						if !found {
							return nil, fmt.Errorf("real request omitted %s", name)
						}
					}
					if err := nativeBrowserModelCommandEnvironment(req); err != nil {
						return nil, err
					}
					add("workspace_read", map[string]any{"version": "agent-code-tools.v1", "path": "index.html", "start_line": 1, "end_line": 10})
					add("command_runtime", map[string]any{"command": "node server.cjs", "run_in_background": true, "timeout": 40000})
				case 1:
					var read map[string]any
					if err := nativeBrowserToolResult(req, "workspace_read", &read); err != nil {
						return nil, err
					}
					if encoded, _ := json.Marshal(read); !strings.Contains(string(encoded), "Workspace preview") {
						return nil, errors.New("workspace_read did not return the actual file")
					}
					var started struct {
						Jobs []struct {
							ID string `json:"id"`
						} `json:"jobs"`
					}
					if err := nativeBrowserToolResult(req, "command_runtime", &started); err != nil {
						return nil, err
					}
					if len(started.Jobs) != 1 || started.Jobs[0].ID == "" {
						return nil, fmt.Errorf("command tool did not return its job: %+v", started)
					}
					serviceJobID = started.Jobs[0].ID
					add("command_runtime", map[string]any{"version": "command-runtime.v2", "action": "wait", "job_id": serviceJobID, "cursor": 0, "max_bytes": 4096, "wait_milliseconds": 5000})
				case 2:
					var observed struct {
						Pages []runner.CommandRuntimeOutputPage `json:"pages"`
					}
					if err := nativeBrowserToolResult(req, "command_runtime", &observed); err != nil {
						return nil, err
					}
					// Use only output returned through the model's real wait tool;
					// browser_navigate verifies the same Job owns the listener.
					var url string
					for _, output := range observed.Pages {
						if output.JobID != serviceJobID || output.State.Terminal() {
							return nil, fmt.Errorf("preview server output has wrong job or terminal state: %+v", output)
						}
						for _, frame := range output.Frames {
							if strings.HasPrefix(strings.TrimSpace(frame.Text), "http://127.0.0.1:") {
								url = strings.TrimSpace(frame.Text)
							}
						}
					}
					if url == "" {
						return nil, errors.New("real command produced no listening URL")
					}
					add("browser_status", map[string]any{"version": "browser_status.v2"})
					add("browser_navigate", map[string]any{"version": "browser_navigate.v2", "url": url, "service_job_id": serviceJobID, "viewport": map[string]int{"width": 1440, "height": 950}})
					add("browser_snapshot", map[string]any{"version": "browser_snapshot.v2"})
				case 3:
					var status application.AgentBrowserView
					if err := nativeBrowserToolResult(req, "browser_status", &status); err != nil {
						return nil, err
					}
					if !status.Capabilities.Available || len(status.Capabilities.SupportedActions) == 0 || status.Capabilities.ViewportMode != browserruntime.AgentBrowserSharedViewport {
						return nil, fmt.Errorf("native status omitted shared page capabilities: %+v", status.Capabilities)
					}
					var nav browserruntime.AgentBrowserNavigation
					if err := nativeBrowserToolResult(req, "browser_navigate", &nav); err != nil {
						return nil, err
					}
					var snap browserruntime.AgentBrowserSnapshot
					if err := nativeBrowserToolResult(req, "browser_snapshot", &snap); err != nil {
						return nil, err
					}
					if !strings.Contains(snap.Text, "Workspace preview") {
						return nil, fmt.Errorf("native snapshot did not see served file: %+v", snap)
					}
					if nav.ViewportMode != browserruntime.AgentBrowserSharedViewport || nav.Viewport == nil || snap.Layout == nil ||
						*nav.Viewport != snap.Layout.Viewport || *nav.Viewport == (browserruntime.AgentBrowserViewport{Width: 1440, Height: 950}) ||
						nav.Viewport.Width <= 0 || nav.Viewport.Height <= 0 {
						return nil, fmt.Errorf("requested size replaced native viewport or evidence is missing: %+v", nav)
					}
					add("browser_click", map[string]any{"version": "browser_click.v2", "snapshot_id": snap.SnapshotID, "target": map[string]any{"name": "Verify preview", "role": "button"}})
				case 4:
					if err := page.SetSurface(callCtx, desktopbrowser.Bounds{}, false); err != nil {
						return nil, err
					}
					var receipt browserruntime.AgentBrowserInteraction
					if err := nativeBrowserToolResult(req, "browser_click", &receipt); err != nil {
						return nil, err
					}
					if !receipt.Dispatched {
						return nil, fmt.Errorf("native click was not dispatched: %+v", receipt)
					}
					add("browser_screenshot", map[string]any{"version": "browser_screenshot.v2"})
					add("browser_snapshot", map[string]any{"version": "browser_snapshot.v2"})
				case 5:
					screenshotRequestIndex = index
					var snap browserruntime.AgentBrowserSnapshot
					if err := nativeBrowserToolResult(req, "browser_snapshot", &snap); err != nil {
						return nil, err
					}
					if !strings.Contains(snap.Text, "Clicked by agent") {
						return nil, fmt.Errorf("real DOM did not receive Agent input: %+v", snap)
					}
					var shot struct {
						Artifact string `json:"artifact_locator"`
						SHA      string `json:"sha256"`
						Bytes    int64  `json:"bytes"`
					}
					if err := nativeBrowserToolResult(req, "browser_screenshot", &shot); err != nil {
						return nil, err
					}
					if shot.Artifact == "" || shot.SHA == "" || shot.Bytes == 0 {
						return nil, fmt.Errorf("screenshot lacks persisted pixels: %+v", shot)
					}
					artifactPath = shot.Artifact
					images := 0
					hasPixelNote := false
					pixelNote := fmt.Sprintf(`"pixels_supplied":%t`, vision == llm.VisionSupported)
					for _, message := range req.Messages {
						images += len(message.Images)
						hasPixelNote = hasPixelNote || strings.Contains(message.Content, pixelNote)
					}
					if (vision == llm.VisionSupported && images != 1) || (vision == llm.VisionUnsupported && images != 0) || !hasPixelNote {
						return nil, fmt.Errorf("model screenshot delivery vision=%s images=%d note=%t", vision, images, hasPixelNote)
					}
					if page.State().URL != snap.CanonicalURL {
						return nil, errors.New("Agent tools navigated a different page than the host tab")
					}
					response.Text = `{"version":"root_lifecycle.v1","action":"wait","message":"Local preview and native interaction verified","reason":"test completed"}`
				default:
					return nil, fmt.Errorf("unexpected additional model workflow step %d", step)
				}
				return response, nil
			}
			router := llm.NewRouter(llm.ModelRef{Provider: provider.Name(), Model: "model"})
			router.RegisterProvider(provider)
			if vision == llm.VisionSupported {
				// Declare the vision fixture's capacity: this test verifies actual
				// screenshot delivery alongside the complete tool catalogue.
				// Context-pressure recovery has separate tests.
				window := llm.DefaultContextWindow()
				window.WindowTokens, window.Source = 64*1024, "native_vision_fixture"
				if err := router.SetContextWindow(llm.ModelRef{Provider: provider.Name(), Model: "model"}, window); err != nil {
					t.Fatal(err)
				}
			}
			execution := application.NewRunExecutionHandoffWithRuntime(st, router, policy.NewDefaultChecker(), application.RunRuntimeDependencies{ExecutionCapabilities: caps, CommandRuntime: commands, AgentBrowser: browser})
			turns := application.NewThreadTurnServiceWithExecutionCapabilities(st, application.NewRunLifecycleControlService(st), execution, caps).WithDefaultCommandRuntime(commands)
			result, err := turns.Execute(ctx, application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: thread.ID, Content: "Preview the workspace HTML and verify its button using the shared browser", OperationKey: "native-preview-first-user-input", RequestedBy: "operator"})
			if err != nil {
				t.Logf("model responses before failure: %d", len(provider.requests))
				checkpoint, _, _ := st.GetSupervisorCheckpoint(context.Background(), run.ID)
				t.Logf("supervisor failure: %s", checkpoint.LastError)
				rounds, _ := st.ListRunSupervisorToolRoundsPage(context.Background(), run.ID, 0, 8)
				for _, round := range rounds {
					for _, call := range round.Calls {
						t.Logf("durable tool %s: status=%s error=%s", call.ToolName, call.Status, call.ErrorCode)
					}
				}
				t.Fatalf("actual Agent tool execution: %v; scripted provider: %v", err, provider.lastError)
			}
			toolCalls := 0
			if result.Execution != nil {
				for _, step := range result.Execution.Execution.Steps {
					toolCalls += step.ToolCalls
				}
			}
			// Five tool rounds and one final reply fit in the current segment.
			if !result.ToolCalled || toolCalls != 9 || workflowStep != 6 || len(provider.requests) != 6+compactions || boundaries != 0 {
				t.Fatalf("unexpected actual tool flow: called=%t tools=%d steps=%d requests=%d boundaries=%d compactions=%d", result.ToolCalled, toolCalls, workflowStep, len(provider.requests), boundaries, compactions)
			}
			profile, err := st.GetRunExecutionProfile(ctx, run.ID)
			if err != nil || profile.Profile != domain.RunExecutionProfileLocal {
				t.Fatalf("ordinary desktop profile=%+v %v", profile, err)
			}
			if artifactPath == "" {
				t.Fatal("missing native screenshot")
			}
			pixels, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(strings.TrimPrefix(artifactPath, "workspace:///"))))
			if err != nil {
				t.Fatal(err)
			}
			capture, err := png.Decode(bytes.NewReader(pixels))
			if err != nil {
				t.Fatal(err)
			}
			red, green, blue, alpha := capture.At(400, 400).RGBA()
			// WebView2 may color-manage PNG output through the Windows display
			// profile. The fixture's solid blue must still be rendered, not a
			// transparent/white image caused by the empty native window region.
			if !(blue > green && green > red && blue-red > 0x4040 && alpha == 0xffff) {
				t.Fatalf("hidden capture did not render actual page background: %x %x %x %x", red, green, blue, alpha)
			}
			observer := observeSharedBrowserNativePage(t, ctx, page)
			if got := observer.evaluate(`document.querySelector('output').textContent`); got != "Clicked by agent" {
				t.Fatalf("host page differs from Agent result: %s", got)
			}
			// Decode the exact native image delivered to the vision model.
			if vision == llm.VisionSupported {
				for _, message := range provider.requests[screenshotRequestIndex].Messages {
					for _, image := range message.Images {
						if !bytes.Equal(image.Data, pixels) {
							t.Fatal("model image differs from the saved native screenshot")
						}
						decoded, err := png.Decode(bytes.NewReader(image.Data))
						if err != nil {
							t.Fatal(err)
						}
						if decoded.Bounds().Dx() < 100 || decoded.Bounds().Dy() < 100 {
							t.Fatalf("native screenshot has invalid dimensions: %v", decoded.Bounds())
						}
					}
				}
			}
		})
	}
}
