package application

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestSupervisorLiveObservationKeepsFreshRefsAndLayoutExceptions(t *testing.T) {
	node := browserruntime.AgentBrowserLayoutNode{Tag: "button", Name: "切换 <svg>", NameSource: "rendered_text", Rect: browserruntime.AgentBrowserRect{X: 12.5, Y: -2, Width: 50, Height: 20}, TabIndex: -1, WhiteSpace: "normal", OverflowX: "visible", TextOverflow: "clip"}
	node.VisibleRect = node.Rect
	nodes := []browserruntime.AgentBrowserLayoutNode{node, node, node, node, node}
	nodes[1].ClientWidth, nodes[1].ScrollWidth = 32, 32
	nodes[2].ClientWidth, nodes[2].ScrollWidth = 30, 90
	nodes[2].VisibleRect.Height = 18
	nodes[3].VisibilityUncertain = true
	nodes[4].Focused = true
	snapshot := browserruntime.AgentBrowserSnapshot{SessionID: "active", SnapshotID: "latest", UntrustedEvidence: true, DocumentEpoch: 3,
		Elements: []browserruntime.AgentBrowserElement{{Ref: "use-me", Role: "button", Name: "切换"}},
		Layout:   &browserruntime.AgentBrowserLayout{Nodes: nodes, Truncated: true, Coverage: "partial"}}
	page, _ := json.Marshal(snapshot)
	env := supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: "browser_snapshot", Status: "completed", Stdout: string(page), Metadata: map[string]string{"untrusted_output": "true"}}
	raw, err := marshalSupervisorToolResultEnvelope(env)
	if err != nil {
		t.Fatal(err)
	}
	call := domain.SupervisorToolCall{ToolName: env.Tool, Status: domain.SupervisorToolCompleted, ResultJSON: string(raw)}
	projected := new(liveToolViews).observation(call, call.ResultJSON)
	t.Logf("snapshot %d -> %d bytes", len(raw), len(projected))
	var result supervisorToolResultEnvelope
	if len(projected) >= len(raw) || json.Unmarshal([]byte(projected), &result) != nil || result.Metadata["untrusted_output"] != "true" {
		t.Fatalf("observation envelope changed")
	}
	var out struct {
		Snapshot string                               `json:"snapshot_id"`
		Elements []browserruntime.AgentBrowserElement `json:"elements"`
		Layout   struct {
			Defaults  map[string]any `json:"node_defaults"`
			Coverage  string
			Truncated bool
			Nodes     []map[string]any
		}
	}
	if err := json.Unmarshal([]byte(result.Stdout), &out); err != nil {
		t.Fatal(err)
	}
	if out.Snapshot != "latest" || len(out.Elements) != 1 || out.Elements[0].Ref != "use-me" || !out.Layout.Truncated || out.Layout.Coverage != "partial" || out.Layout.Defaults["overflow_x"] != "visible" || out.Layout.Defaults["visibility_uncertain"] != nil || len(out.Layout.Nodes) != 5 {
		t.Fatal("lost latest refs, coverage or state")
	}
	got := out.Layout.Nodes
	if got[1]["scroll_width"] != nil || got[1]["client_width"] != float64(32) ||
		got[2]["scroll_width"] != float64(90) || got[2]["client_width"] != float64(30) ||
		!strings.Contains(result.Stdout, "Omitted node scroll_width equals client_width") {
		t.Fatal("lost a width or changed overflow evidence")
	}
	if got[0]["visible_rect"] != nil || got[0]["rect"].([]any)[0] != 12.5 || got[2]["visible_rect"].([]any)[3] != float64(18) || got[3]["visibility_uncertain"] != true || got[4]["focused"] != true || got[0]["name"] != node.Name {
		t.Fatal("changed box, uncertainty or labels")
	}
	if other, err := supervisorToolContextResult(call); err != nil || other != string(raw) {
		t.Fatal("changed durable observation")
	}
	call.Status = domain.SupervisorToolFailed
	if new(liveToolViews).observation(call, call.ResultJSON) != string(raw) {
		t.Fatal("changed a failed snapshot")
	}
}
func TestSupervisorLiveObservationRunCodeReportsEphemeralState(t *testing.T) {
	metadata := map[string]string{"program_reads": "[]", "capability_generation": strings.Repeat("a", 64), "root_fingerprint": strings.Repeat("b", 64), "artifact_stdout_id": "art"}
	env := supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: "run_code", Status: "completed", Stdout: `{"result":"hello","tool_calls":0}`, Metadata: metadata}
	raw, err := marshalSupervisorToolResultEnvelope(env)
	if err != nil {
		t.Fatal(err)
	}
	call := domain.SupervisorToolCall{ToolName: env.Tool, Status: domain.SupervisorToolCompleted, ResultJSON: string(raw)}
	var result supervisorToolResultEnvelope
	view := new(liveToolViews).observation(call, call.ResultJSON)
	if json.Unmarshal([]byte(view), &result) != nil || result.Metadata["root_fingerprint"] != "" || result.Metadata["program_reads"] != "[]" || result.Metadata["artifact_stdout_id"] != "art" || !strings.Contains(result.Metadata["execution"], "no files written") || result.Stdout != env.Stdout {
		t.Fatal("read-only execution or evidence changed")
	}
	env.Truncated = true
	raw, _ = marshalSupervisorToolResultEnvelope(env)
	if new(liveToolViews).observation(call, string(raw)) != string(raw) {
		t.Fatal("changed a truncated receipt")
	}
}

func TestSupervisorLiveObservationLayoutReuseIsRequestLocal(t *testing.T) {
	var views liveToolViews
	coverage := strings.Repeat("visibility uncertain for clipped nodes. ", 15)
	render := func(v *liveToolViews, id string, epoch uint64, focus, clipped bool) (string, map[string]any) {
		node := browserruntime.AgentBrowserLayoutNode{Tag: "button", Name: "Open", NameSource: "rendered_text", Rect: browserruntime.AgentBrowserRect{Width: 100, Height: 32}, OverflowX: "visible"}
		node.VisibleRect = node.Rect
		nodes := []browserruntime.AgentBrowserLayoutNode{node, node, node, node, node, node}
		nodes[2].Focused = focus
		page := browserruntime.AgentBrowserSnapshot{SessionID: "live", CanonicalURL: "https://example.test", DocumentEpoch: epoch, SnapshotID: id, UntrustedEvidence: true,
			Truncated: clipped, Elements: []browserruntime.AgentBrowserElement{{Ref: "action-" + id, Name: "Open"}},
			Layout: &browserruntime.AgentBrowserLayout{Nodes: nodes, Coverage: coverage, Truncated: true, Animations: &browserruntime.AgentBrowserAnimationState{Running: 3}}}
		body, _ := json.Marshal(page)
		envelope := supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: "browser_snapshot", Status: "completed", Stdout: string(body)}
		raw, _ := marshalSupervisorToolResultEnvelope(envelope)
		call := domain.SupervisorToolCall{ToolName: envelope.Tool, ResultJSON: string(raw), Status: domain.SupervisorToolCompleted}
		current := v.observation(call, call.ResultJSON)
		var output map[string]any
		if json.Unmarshal([]byte(current), &envelope) != nil || json.Unmarshal([]byte(envelope.Stdout), &output) != nil || !strings.Contains(envelope.Stdout, "action-"+id) || call.ResultJSON != string(raw) {
			t.Fatal("fresh references or durable output changed")
		}
		return current, output["layout"].(map[string]any)
	}
	first, full := render(&views, "a", 2, false, false)
	second, delta := render(&views, "b", 2, true, false)
	if len(second) >= len(first) || full["nodes_from"] != nil || delta["nodes_from"].(map[string]any)["snapshot_id"] != "a" || delta["truncated"] != true || delta["animations"] == nil || strings.Contains(second, "action-a") {
		t.Fatal("missing current evidence or wrong base")
	}
	if full["coverage"] != coverage || delta["coverage_from"] != "a" || delta["coverage"] != nil {
		t.Fatal("missing full base or reference to repeated coverage")
	}
	nodes := delta["nodes"].([]any)
	if nodes[0] != float64(0) || nodes[2].(map[string]any)["focused"] != true {
		t.Fatal("lost current focused node")
	}
	third, again := render(&views, "c", 2, false, false)
	if again["nodes_from"].(map[string]any)["snapshot_id"] != "a" {
		t.Fatal("chained delta")
	}
	coverage = "changed coverage: " + coverage
	_, changed := render(&views, "changed", 2, false, false)
	if changed["coverage"] != coverage || changed["coverage_from"] != nil {
		t.Fatal("changed coverage was lost")
	}
	_, fresh := render(new(liveToolViews), "c", 2, false, false)
	if fresh["coverage"] != coverage || fresh["coverage_from"] != nil {
		t.Fatal("coverage referenced another request")
	}
	_, other := render(&views, "d", 3, false, false)
	_, incomplete := render(&views, "e", 3, false, true)
	if fresh["nodes_from"] != nil || other["nodes_from"] != nil || incomplete["nodes_from"] != nil {
		t.Fatal("stale base after folding, navigation or clipping")
	}
	t.Logf("snapshot bytes %d / %d / %d", len(first), len(second), len(third))
}

func TestSupervisorLiveObservationReusesOnlyTheLegendAcrossNavigation(t *testing.T) {
	coverage := strings.Repeat("Rectangular measurements do not prove visibility. ", 15)
	body := strings.Repeat("Current page. ", 30)
	page := func(session, id, legend string, epoch uint64, clipped bool) string {
		node := browserruntime.AgentBrowserLayoutNode{Tag: "main", ClientWidth: 50, ScrollWidth: 50}
		b, err := json.Marshal(browserruntime.AgentBrowserSnapshot{
			SessionID: session, SnapshotID: id, CanonicalURL: "https://example.test/" + id, DocumentEpoch: epoch,
			Text: body, Truncated: clipped, UntrustedEvidence: true,
			Elements: []browserruntime.AgentBrowserElement{{Ref: "action-" + id}},
			Layout:   &browserruntime.AgentBrowserLayout{Coverage: legend, Nodes: []browserruntime.AgentBrowserLayoutNode{node, node, node}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	_, first, ok := compactBrowserLayout(page("one", "first", coverage, 1, false), nil)
	if !ok || first == nil {
		t.Fatal("missing base")
	}
	raw := page("one", "second", coverage, 2, false)
	second, next, ok := compactBrowserLayout(raw, first)
	if !ok || next == nil || !strings.Contains(second, `"coverage_from":"first"`) {
		t.Fatal("missing shared legend")
	}
	for _, tc := range []struct {
		id, session, legend string
		clipped, share      bool
	}{
		{"third", "one", coverage, false, true},
		{"foreign", "two", coverage, false, false},
		{"changed", "one", coverage + "Extra limit.", false, false},
		{"truncated", "one", coverage, true, false},
	} {
		out, _, ok := compactBrowserLayout(page(tc.session, tc.id, tc.legend, 3, tc.clipped), next)
		if !ok || strings.Contains(out, `"coverage_from":"first"`) != tc.share || strings.Contains(out, tc.legend) == tc.share ||
			strings.Contains(out, "nodes_from") || strings.Contains(out, "text_from") || !strings.Contains(out, body) ||
			!strings.Contains(out, "action-"+tc.id) || strings.Contains(out, "action-second") {
			t.Fatalf("wrong legend or stale page for %s", tc.id)
		}
	}
	incomplete := strings.Replace(raw, `,"scroll_width":50`, "", 1)
	if incomplete == raw {
		t.Fatal("fixture lacks width")
	}
	if _, _, ok := compactBrowserLayout(incomplete, first); ok {
		t.Fatal("inferred absent scroll width")
	}
}

func TestSupervisorLiveObservationRunCodePreservesLiteralEscapes(t *testing.T) {
	const source = `<svg><text>& \u003c</text></svg>`
	data, _ := json.Marshal(map[string]any{"result": source, "large": json.Number("9007199254740993")})
	env := supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: "run_code", Status: "completed", Stdout: string(data), Metadata: map[string]string{"program_reads": "[]", "root_fingerprint": strings.Repeat("a", 64), "capability_generation": strings.Repeat("b", 64)}}
	raw, _ := marshalSupervisorToolResultEnvelope(env)
	call := domain.SupervisorToolCall{ToolName: env.Tool, ResultJSON: string(raw), Status: domain.SupervisorToolCompleted}
	got := new(liveToolViews).observation(call, call.ResultJSON)
	var result struct {
		Result string
		Large  json.Number
	}
	if !strings.Contains(got, "<svg>") || json.Unmarshal([]byte(got), &env) != nil || json.Unmarshal([]byte(env.Stdout), &result) != nil || result.Result != source || result.Large != "9007199254740993" || call.ResultJSON != string(raw) {
		t.Fatal("escaped text, precision or stored evidence changed")
	}
}

func TestSupervisorLiveObservationPreservesNavigationEvidence(t *testing.T) {
	for _, session := range []string{"same", "other", ""} {
		item := supervisorToolResultEnvelope{
			Version: supervisorToolResultVersion, Tool: "browser_click", Status: "completed",
			Stdout:   `{"session_id":"same","document_epoch":9,"action":"click","dispatched":true}`,
			Metadata: map[string]string{"agent_browser_session_id": session, "manager_boot_id": "host", "untrusted_output": "true", "origin": "page"},
		}
		raw, err := marshalSupervisorToolResultEnvelope(item)
		if err != nil {
			t.Fatal(err)
		}
		call := domain.SupervisorToolCall{ToolName: item.Tool, Status: domain.SupervisorToolCompleted, ResultJSON: string(raw)}
		view := new(liveToolViews).observation(call, call.ResultJSON)
		if session != "same" {
			if view != string(raw) {
				t.Fatal("changed mismatched session")
			}
			continue
		}
		var got supervisorToolResultEnvelope
		if json.Unmarshal([]byte(view), &got) != nil || got.Stdout != item.Stdout || got.Metadata["untrusted_output"] != "true" || got.Metadata["origin"] != "page" || len(got.Metadata) != 2 || call.ResultJSON != string(raw) {
			t.Fatal("lost or modified action evidence")
		}
	}
}

func TestSupervisorLiveObservationOnlyReusesUnchangedPageText(t *testing.T) {
	text := strings.Repeat("Visible body text. ", 50)
	makePage := func(id, body string, epoch uint64, truncated bool) string {
		n := browserruntime.AgentBrowserLayoutNode{Tag: "p", Name: "Visible", WhiteSpace: "normal"}
		nodes := []browserruntime.AgentBrowserLayoutNode{n, n, n, n}
		nodes[0].WhiteSpace = "nowrap"
		raw, err := json.Marshal(browserruntime.AgentBrowserSnapshot{
			SessionID: "session", CanonicalURL: "https://example.test", SnapshotID: id, Text: body,
			DocumentEpoch: epoch, Truncated: truncated, UntrustedEvidence: true,
			Elements: []browserruntime.AgentBrowserElement{{Ref: id + "-ref", Name: "Play"}},
			Layout:   &browserruntime.AgentBrowserLayout{Nodes: nodes, Animations: &browserruntime.AgentBrowserAnimationState{Running: 0, Paused: 1}},
		})
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	first, base, ok := compactBrowserLayout(makePage("A", text, 5, false), nil)
	if !ok || base == nil || !strings.Contains(first, text) || !strings.Contains(first, `"white_space":"nowrap"`) || base.defaults["white_space"] != "normal" {
		t.Fatal("missing full page or missing whitespace exception")
	}
	for _, tc := range []struct {
		name, body       string
		epoch            uint64
		truncated, reuse bool
	}{
		{"same", text, 5, false, true},
		{"changed", text + "changed", 5, false, false},
		{"navigated", text, 6, false, false},
		{"incomplete", text, 5, true, false},
	} {
		got, _, ok := compactBrowserLayout(makePage("B", tc.body, tc.epoch, tc.truncated), base)
		if !ok || strings.Contains(got, `"text_from":"A"`) != tc.reuse || strings.Contains(got, tc.body) == tc.reuse ||
			!strings.Contains(got, `"ref":"B-ref"`) || !strings.Contains(got, `"paused":1`) ||
			strings.Contains(got, `"ref":"A-ref"`) {
			t.Fatalf("%s: changed live facts", tc.name)
		}
	}
}

func TestSupervisorLiveObservationTextAndLayoutHaveIndependentSources(t *testing.T) {
	text := strings.Repeat("Pelican & bike. ", 240)
	changed := text + "Now paused."
	build := func(id, body string, x float64, running int) string {
		page := browserruntime.AgentBrowserSnapshot{
			SessionID: "session", SnapshotID: id, CanonicalURL: "https://example.test", DocumentEpoch: 1,
			Text: body, UntrustedEvidence: true, Elements: []browserruntime.AgentBrowserElement{{Ref: "button-" + id, Name: "Play"}},
		}
		if x > 0 {
			rect := browserruntime.AgentBrowserRect{X: x, Width: 100, Height: 24}
			n := browserruntime.AgentBrowserLayoutNode{Tag: "button", Name: "Play", Rect: rect, VisibleRect: rect}
			page.Layout = &browserruntime.AgentBrowserLayout{
				Nodes:      []browserruntime.AgentBrowserLayoutNode{n, n, n},
				Animations: &browserruntime.AgentBrowserAnimationState{Running: running},
			}
		}
		raw, err := marshalSupervisorModelJSON(page)
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	var base *liveLayoutBase
	for _, tc := range []struct {
		id, body            string
		x                   float64
		running             int
		textFrom, nodesFrom string
	}{
		{"first", text, 0, 0, "", ""},
		{"layout", text, 10, 3, "first", ""},
		{"paused", changed, 10, 0, "", "layout"},
		{"resume", changed, 10, 3, "paused", "layout"},
		{"moved", changed, 80, 2, "paused", ""},
		{"plain", changed, 0, 0, "paused", ""},
	} {
		raw := build(tc.id, tc.body, tc.x, tc.running)
		got, next, ok := compactBrowserLayout(raw, base)
		var out struct {
			Text     string                               `json:"text"`
			TextFrom string                               `json:"text_from"`
			Elements []browserruntime.AgentBrowserElement `json:"elements"`
			Layout   struct {
				NodesFrom struct {
					ID string `json:"snapshot_id"`
				} `json:"nodes_from"`
				Animations *browserruntime.AgentBrowserAnimationState `json:"animations"`
			} `json:"layout"`
		}
		if !ok || next == nil || json.Unmarshal([]byte(got), &out) != nil ||
			out.TextFrom != tc.textFrom || out.Layout.NodesFrom.ID != tc.nodesFrom ||
			tc.textFrom == "" && out.Text != tc.body || tc.textFrom != "" && out.Text != "" ||
			len(out.Elements) != 1 || out.Elements[0].Ref != "button-"+tc.id ||
			tc.x > 0 && (out.Layout.Animations == nil || out.Layout.Animations.Running != tc.running) {
			t.Fatalf("stale or missing evidence in %s", tc.id)
		}
		if tc.id == "moved" && !strings.Contains(got, `"rect":[80,0,100,24]`) {
			t.Fatal("new position was omitted")
		}
		base = next
	}
}

func TestSupervisorLiveObservationTextOnlyReuseStaysInScope(t *testing.T) {
	body := strings.Repeat("Page text. ", 300)
	snapshot := browserruntime.AgentBrowserSnapshot{SessionID: "s", SnapshotID: "first", CanonicalURL: "https://example.test", DocumentEpoch: 1, Text: body, UntrustedEvidence: true}
	render := func(views *liveToolViews, page browserruntime.AgentBrowserSnapshot, authority string, metadata map[string]string) string {
		t.Helper()
		raw, err := marshalSupervisorModelJSON(page)
		if err != nil {
			t.Fatal(err)
		}
		envelope := supervisorToolResultEnvelope{Version: supervisorToolResultVersion, Tool: "browser_snapshot", Status: "completed", Stdout: raw, Metadata: metadata}
		wire, err := marshalSupervisorModelJSON(envelope)
		if err != nil {
			t.Fatal(err)
		}
		call := domain.SupervisorToolCall{ToolName: envelope.Tool, Status: domain.SupervisorToolCompleted, AuthorityJSON: authority, ResultJSON: wire}
		got := views.observation(call, wire)
		if call.ResultJSON != wire || json.Unmarshal([]byte(got), &envelope) != nil {
			t.Fatal("invalid live or durable result")
		}
		return envelope.Stdout
	}
	var views liveToolViews
	first := render(&views, snapshot, "{}", nil)
	snapshot.SnapshotID = "second"
	second := render(&views, snapshot, "{}", nil)
	if !strings.Contains(first, body) || strings.Contains(second, body) || !strings.Contains(second, `"text_from":"first"`) || len(second) >= len(first) {
		t.Fatal("failed to reuse an already compact text-only snapshot")
	}
	t.Logf("text-only snapshot stdout: %d -> %d bytes", len(first), len(second))
	for _, tc := range []string{"new request", "different document", "other URL", "other session", "clipped", "missing trust", "authority change", "manager restart", "metadata conflict", "changed body"} {
		t.Run(tc, func(t *testing.T) {
			local, p, authority := views, snapshot, "{}"
			p.SnapshotID = "third"
			var metadata map[string]string
			switch tc {
			case "new request":
				local = liveToolViews{}
			case "different document":
				p.DocumentEpoch++
			case "other URL":
				p.CanonicalURL += "x"
			case "other session":
				p.SessionID = "other"
			case "clipped":
				p.Truncated = true
			case "missing trust":
				p.UntrustedEvidence = false
			case "authority change":
				authority = `{"permission_revision":2}`
			case "manager restart":
				metadata = map[string]string{"manager_boot_id": "new"}
			case "metadata conflict":
				metadata = map[string]string{"agent_browser_session_id": "different", "untrusted_output": "true"}
			case "changed body":
				p.Text += "Changed"
			}
			got := render(&local, p, authority, metadata)
			if !strings.Contains(got, p.Text) || strings.Contains(got, "text_from") {
				t.Fatal("invalid text reuse")
			}
		})
	}
}
