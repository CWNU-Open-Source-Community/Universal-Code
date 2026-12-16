package toolgateway

import (
	"context"
	"encoding/json"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/policy"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v5"
)

type agentBrowserGatewayProbe struct{ calls int }

func (p *agentBrowserGatewayProbe) ExecuteAgentBrowserAction(context.Context, AgentBrowserExecutionScope, ToolName, json.RawMessage) (BrowserActionExecutionResult, error) {
	p.calls++
	return BrowserActionExecutionResult{Content: `{"ok":true}`}, nil
}
func TestAgentBrowserV2ProtocolIsExplicitAndTyped(t *testing.T) {
	valid := map[ToolName]string{BrowserNavigateTool: `{"version":"browser_navigate.v2","url":"https://developer.mozilla.org/en-US/#guide"}`, BrowserClickTool: `{"version":"browser_click.v2","snapshot_id":"snap-1","element_ref":"ref-1"}`, BrowserTypeTool: `{"version":"browser_type.v2","snapshot_id":"snap-1","element_ref":"ref-1","value":"public search","mode":"replace"}`, BrowserKeyTool: `{"version":"browser_key.v2","key":"Enter"}`, BrowserScrollTool: `{"version":"browser_scroll.v2","delta_x":0,"delta_y":800}`}
	for name, p := range valid {
		if _, e := NormalizeBrowserActionPayload(name, json.RawMessage(p)); e != nil {
			t.Errorf("%s %v", name, e)
		}
		d, ok := AgentBrowserToolDefinition(name)
		if !ok || !strings.Contains(string(d.InputSchema), string(name)+".v2") {
			t.Fatalf("missing v2 schema %s", name)
		}
	}
	bad := []struct {
		name ToolName
		raw  string
	}{{BrowserKeyTool, `{"version":"browser_key.v2","key":"Control+L"}`}, {BrowserKeyTool, `{"version":"browser_key.v1","key":"Enter"}`}, {BrowserScrollTool, `{"version":"browser_scroll.v2","delta_x":0,"delta_y":10001}`}, {BrowserNavigateTool, `{"version":"browser_navigate.v3","url":"https://example.org"}`}, {BrowserNavigateTool, `{"version":"browser_navigate.v1","url":"https://example.org"}`}, {BrowserClickTool, `{"version":"browser_click.v2","selector":"#publish"}`}, {BrowserNavigateTool, `{"version":"browser_navigate.v2","url":"https://user:password@example.org"}`}, {BrowserNavigateTool, `{"version":"browser_navigate.v2","url":"file:///D:/secret"}`}, {BrowserTypeTool, `{"version":"browser_type.v2","snapshot_id":"s","element_ref":"r","value":"text","mode":"replace","confirmed":true}`}}
	for _, item := range bad {
		if _, e := NormalizeBrowserActionPayload(item.name, json.RawMessage(item.raw)); e == nil {
			t.Fatalf("invalid accepted %s", item.raw)
		}
	}
}
func TestAgentBrowserGatewayRoutesV2WithoutLegacyFallback(t *testing.T) {
	a := AgentBrowserCallAuthority{ProtocolVersion: AgentBrowserAuthorityVersion, RunID: "run-browser", MissionID: "mission-browser", SessionID: "session-browser", RootAgentID: "root-browser", WorkspaceID: "workspace-browser", Surface: domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhaseDeliver, Role: domain.AgentRoleRoot, Profile: domain.ProfileCode, PermissionMode: domain.RunExecutionPermissionFullAccess, ModeRevision: 1, PermissionSnapshotID: "permission-browser", PermissionRevision: 1, PermissionActivation: 2, RunAuthorizationFence: 3, ManagerBootID: "boot-browser", BrowserSessionID: "managed-browser", SessionGeneration: 1}
	a.Generation = a.Fingerprint()
	auth, _ := json.Marshal(a)
	call := ToolCall{Name: BrowserNavigateTool, Payload: json.RawMessage(`{"version":"browser_navigate.v2","url":"https://example.org"}`), OperationKey: "browser-operation", RunID: a.RunID, MissionID: a.MissionID, AgentID: a.RootAgentID, AgentAttemptID: "attempt-browser", SessionID: a.SessionID, WorkspaceID: a.WorkspaceID, Surface: a.Surface, Phase: a.Phase, Role: a.Role, Profile: a.Profile, PermissionMode: a.PermissionMode, ModeRevision: a.ModeRevision, PermissionSnapshotID: a.PermissionSnapshotID, PermissionRevision: a.PermissionRevision, PermissionGeneration: a.PermissionActivation, RunAuthorizationFence: a.RunAuthorizationFence, CapabilityGeneration: a.Generation, LeaseID: "lease-browser", LeaseGeneration: 1, SupervisorTurn: 1, SupervisorToolCallID: "call-browser", RequestedBy: "run_supervisor", AgentBrowserAuthority: auth}
	probe := &agentBrowserGatewayProbe{}
	legacy := &browserActionExecutorStub{}
	gateway := New(nil, policy.NewDefaultChecker()).WithAgentBrowserExecutor(probe).WithBrowserActionExecutor(legacy)
	if _, e := gateway.Invoke(t.Context(), call); e != nil || probe.calls != 1 || legacy.calls != 0 {
		t.Fatalf("v2 routing %v %+v %+v", e, probe, legacy)
	}
	wrong := call
	wrong.PermissionGeneration++
	if _, e := gateway.Invoke(t.Context(), wrong); e == nil || probe.calls != 1 || legacy.calls != 0 {
		t.Fatal("authority mismatch was dispatched or fell back")
	}
	wrong = call
	wrong.Payload = json.RawMessage(`{"version":"browser_navigate.v3","url":"https://example.org"}`)
	if _, e := gateway.Invoke(t.Context(), wrong); e == nil || legacy.calls != 0 {
		t.Fatal("unknown protocol fell back")
	}
}

func TestAgentBrowserSpaceKeySchemaMatchesNormalization(t *testing.T) {
	definition, ok := AgentBrowserToolDefinition(BrowserKeyTool)
	if !ok || !strings.Contains(definition.Description, "Space is available only in a focused offline workspace preview") {
		t.Fatal("missing preview-only Space guidance")
	}
	schema, err := jsonschema.CompileString("browser_key.json", string(definition.InputSchema))
	if err != nil {
		t.Fatal(err)
	}
	for _, fields := range []string{
		`"key":"Space"`, `"key":" "`, `"key":"space"`, `"key":"Spacebar"`, `"key":"x"`, `"key":"Shift+Space"`,
		`"key":"Space","modifiers":2`, `"key":"Space","text":"x"`, `"key":"Space","value":"x"`,
	} {
		raw := []byte(`{"version":"browser_key.v2",` + fields + `}`)
		var payload any
		if err := json.Unmarshal(raw, &payload); err != nil {
			t.Fatal(err)
		}
		_, err := NormalizeAgentBrowserPayload(BrowserKeyTool, raw)
		valid := fields == `"key":"Space"`
		if (err == nil) != valid || (schema.Validate(payload) == nil) != valid {
			t.Fatalf("Space schema or normalization mismatch for %s: %v", raw, err)
		}
	}
}

func TestAgentBrowserPreviewEvidenceGuidance(t *testing.T) {
	for _, name := range []ToolName{BrowserMoveTool, BrowserClickTool} {
		definition, ok := AgentBrowserToolDefinition(name)
		if !ok || !strings.Contains(definition.Description, "layout.viewport") || !strings.Contains(definition.Description, "screenshot.viewport") ||
			!strings.Contains(definition.Description, "Never fill viewport with image_width or image_height") ||
			!strings.Contains(definition.Description, "x * viewport.width/image_width and y * viewport.height/image_height") {
			t.Fatalf("missing pointer viewport guidance for %s", name)
		}
	}
	for _, name := range []ToolName{BrowserNavigateTool, BrowserScreenshotTool} {
		definition, ok := AgentBrowserToolDefinition(name)
		if !ok || !strings.Contains(definition.Description, "only if the model can receive pixels or the user explicitly requests a screenshot") ||
			strings.Contains(definition.Description, "then browser_screenshot") || strings.Contains(definition.Description, "and request browser_screenshot") {
			t.Fatalf("unconditional screenshot guidance for %s", name)
		}
	}
	snapshot, _ := AgentBrowserToolDefinition(BrowserSnapshotTool)
	for _, phrase := range []string{
		"layout.images", "broken, pending and limited", "Sibling files are unavailable offline",
		"layout.svg_parse.parsed", "excluding skipped or unsupported values", "layout.svg_parse.unparsed",
		"ordinal starts at 1", "no failures among checked attributes", "truncated", "retest", "Missing hints do not establish full SVG validity",
		"SVG outer boxes only", "layout.svg_groups.boxes", "rect=[x,y,width,height] in viewport CSS pixels",
		"svg_groups.truncated", "cannot prove pixel visibility, occlusion or contact",
		"layout.animations", "including zeros", "css_named_without_keyframes",
		"layout.animations.svg_transform_overlaps", "transform keyframes use replace", "may override the same SVG element's transform attribute", "Check placement before editing",
		"duration and @keyframes", "cannot verify canvas, SVG SMIL or scripted frame loops",
	} {
		if !strings.Contains(snapshot.Description, phrase) {
			t.Fatalf("snapshot missing %q", phrase)
		}
	}
}

func TestAgentBrowserWorkspacePreviewNavigationSchemaAndPayload(t *testing.T) {
	definition, ok := AgentBrowserToolDefinition(BrowserNavigateTool)
	if !ok || !strings.Contains(definition.Description, "workspace_path") || !strings.Contains(definition.Description, "shared_current") ||
		!strings.Contains(definition.Description, "workspace_path and viewport") || !strings.Contains(definition.Description, "viewport_mode=workspace_preview") ||
		!strings.Contains(definition.Description, "image_width") || !strings.Contains(definition.Description, "image_height") ||
		!strings.Contains(definition.Description, "sandboxed frame") || !strings.Contains(definition.Description, "layout and interactive refs") ||
		!strings.Contains(definition.Description, "browser_screenshot") || strings.Contains(definition.Description, "reject viewport") {
		t.Fatalf("navigation capabilities are missing or stale: %s", definition.Description)
	}
	compiler := jsonschema.NewCompiler()
	if err := compiler.AddResource("navigate.json", strings.NewReader(string(definition.InputSchema))); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile("navigate.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		fields string
		valid  bool
	}{
		{`"workspace_path":"预览/demo.html","viewport":{"width":1440,"height":950}`, true},
		{`"workspace_path":"plot.SVG"`, true},
		{`"url":"http://127.0.0.1:8000/","service_job_id":"job-1"`, true},
		{`"workspace_path":"index.csv"`, false},
		{`"workspace_path":null`, false},
		{`"workspace_path":"index.html","viewport":null`, false},
		{`"workspace_path":"index.html","viewport":{"width":239,"height":950}`, false},
		{`"workspace_path":"index.html","url":"https://example.org/"`, false},
		{`"workspace_path":"index.html","url":null`, false},
		{`"workspace_path":"index.html","service_job_id":"job-1"`, false},
		{`"workspace_path":"index.html","sensitive_intent":{"version":"browser_sensitive_intent.v1","effect":"external_write","target":"https://example.org/","description":"Publish","document_epoch":1}`, false},
		{`"viewport":{"width":1440,"height":950}`, false},
	} {
		payload := `{"version":"browser_navigate.v2",` + tc.fields + `}`
		var decoded any
		if err := json.Unmarshal([]byte(payload), &decoded); err != nil {
			t.Fatal(err)
		}
		canonical, err := NormalizeBrowserActionPayload(BrowserNavigateTool, json.RawMessage(payload))
		if (err == nil) != tc.valid || (schema.Validate(decoded) == nil) != tc.valid {
			t.Fatalf("normalization or schema mismatch for %s: %s, %v", payload, canonical, err)
		}
		if tc.valid {
			second, err := NormalizeBrowserActionPayload(BrowserNavigateTool, canonical)
			if err != nil || string(second) != string(canonical) {
				t.Fatalf("unstable durable payload: %s => %s, %v", canonical, second, err)
			}
		}
	}
	for _, path := range []string{"../secret.html", "/absolute.html", "C:/users/page.html", "file:///x.html", "a\\b.html", "a//b.svg", "a/./b.html"} {
		raw, _ := json.Marshal(AgentBrowserPayload{Version: "browser_navigate.v2", WorkspacePath: path})
		if _, err := NormalizeBrowserActionPayload(BrowserNavigateTool, raw); err == nil {
			t.Fatalf("invalid preview path accepted: %q", path)
		}
	}
	if _, err := NormalizeBrowserActionPayload(BrowserSnapshotTool, json.RawMessage(`{"version":"browser_snapshot.v2","workspace_path":"file.svg"}`)); err == nil {
		t.Fatal("preview path accepted on snapshot")
	}
}

func TestAgentBrowserUploadPayloadRequiresSensitiveIntentAndBoundedPath(t *testing.T) {
	sensitive := `"sensitive_intent":{"version":"browser_sensitive_intent.v1","effect":"external_write","target":"https://example.com/upload","description":"Attach the operator-selected workspace report to the support form","document_epoch":7}`
	valid := []string{
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs/report.pdf",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","target":{"name":"Upload report","role":"button"},"workspace_path":"docs/report.pdf",` + sensitive + `}`,
	}
	for _, raw := range valid {
		if _, e := NormalizeAgentBrowserPayload(BrowserUploadTool, json.RawMessage(raw)); e != nil {
			t.Fatalf("valid upload rejected: %v", e)
		}
	}
	if _, ok := AgentBrowserToolDefinition(BrowserUploadTool); !ok {
		t.Fatal("upload tool definition missing")
	}
	bad := []string{
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs/report.pdf"}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"C:/secrets/key.pem",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"../../secrets/key.pem",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"/etc/passwd",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs\\report.pdf",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs\u0000report.pdf",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs//report.pdf",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs/report.pdf","value":"x",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs/report.pdf","element_ref2":"x",` + sensitive + `}`,
		`{"version":"browser_upload.v2","snapshot_id":"snap-1","element_ref":"ref-1","workspace_path":"docs/report.pdf","sensitive_intent":{"version":"browser_sensitive_intent.v1","effect":"external_delete","target":"https://example.com/upload","description":"wrong effect","document_epoch":7}}`,
		`{"version":"browser_upload.v2","target":{"name":"Upload","role":"button"},"workspace_path":"docs/report.pdf",` + sensitive + `}`,
	}
	for _, raw := range bad {
		if _, e := NormalizeAgentBrowserPayload(BrowserUploadTool, json.RawMessage(raw)); e == nil {
			t.Fatalf("invalid upload accepted: %s", raw)
		}
	}
}

func TestAgentBrowserSensitiveIntentSchemaMatchesNormalization(t *testing.T) {
	for _, tc := range []struct {
		name   string
		tool   ToolName
		effect string
		valid  bool
	}{
		{"upload write", BrowserUploadTool, "external_write", true},
		{"upload missing intent", BrowserUploadTool, "", false},
		{"upload delete", BrowserUploadTool, "external_delete", false},
		{"click without intent", BrowserClickTool, "", true},
		{"click delete", BrowserClickTool, "external_delete", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			definition, ok := AgentBrowserToolDefinition(tc.tool)
			if !ok {
				t.Fatal("missing browser tool definition")
			}
			compiler := jsonschema.NewCompiler()
			if err := compiler.AddResource("browser-action.json", strings.NewReader(string(definition.InputSchema))); err != nil {
				t.Fatal(err)
			}
			schema, err := compiler.Compile("browser-action.json")
			if err != nil {
				t.Fatal(err)
			}
			payload := map[string]any{"version": string(tc.tool) + ".v2", "snapshot_id": "snap-1", "element_ref": "ref-1"}
			if tc.tool == BrowserUploadTool {
				payload["workspace_path"] = "docs/report.pdf"
			}
			if tc.effect != "" {
				payload["sensitive_intent"] = map[string]any{"version": "browser_sensitive_intent.v1", "effect": tc.effect,
					"target": "https://example.com/upload", "description": "Perform the selected external action", "document_epoch": 7}
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			var decoded any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatal(err)
			}
			if err := schema.Validate(decoded); (err == nil) != tc.valid {
				t.Fatalf("schema valid=%t, want %t: %v", err == nil, tc.valid, err)
			}
			if _, err := NormalizeAgentBrowserPayload(tc.tool, raw); (err == nil) != tc.valid {
				t.Fatalf("normalization valid=%t, want %t: %v", err == nil, tc.valid, err)
			}
		})
	}
}

func TestAgentBrowserScopedAuthorityBindsOriginsAndMode(t *testing.T) {
	base := AgentBrowserCallAuthority{ProtocolVersion: AgentBrowserAuthorityVersion, RunID: "run-scoped", MissionID: "mission-scoped", SessionID: "session-scoped", RootAgentID: "root-scoped", WorkspaceID: "workspace-scoped", Surface: domain.ExecutionSurfaceCode, Phase: domain.ExecutionPhaseDeliver, Role: domain.AgentRoleRoot, Profile: domain.ProfileCode, PermissionMode: domain.RunExecutionPermissionFullAccess, ModeRevision: 1, PermissionSnapshotID: "permission-scoped", PermissionRevision: 1, PermissionActivation: 2, RunAuthorizationFence: 3, ManagerBootID: "boot-scoped", BrowserSessionID: "managed-scoped", SessionGeneration: 1}
	base.Generation = base.Fingerprint()
	raw, err := json.Marshal(base)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "declared_origins") || strings.Contains(string(raw), "scope_fingerprint") {
		t.Fatal("unscoped authority fingerprint material changed")
	}
	if err := base.Validate(); err != nil {
		t.Fatalf("unscoped Full authority rejected: %v", err)
	}
	scope, err := browserruntime.NewAgentBrowserOriginScope([]string{"https://example.com", "http://localhost:3000"})
	if err != nil {
		t.Fatal(err)
	}
	scoped := base
	scoped.PermissionMode = domain.RunExecutionPermissionAuto
	scoped.DeclaredOrigins = []string{"https://example.com", "http://localhost:3000"}
	scoped.ScopeFingerprint = scope.Fingerprint
	scoped.Generation = scoped.Fingerprint()
	if err := scoped.Validate(); err != nil {
		t.Fatalf("scoped auto authority rejected: %v", err)
	}
	ask := scoped
	ask.PermissionMode = domain.RunExecutionPermissionAsk
	ask.Generation = ask.Fingerprint()
	if err := ask.Validate(); err != nil {
		t.Fatalf("scoped ask authority rejected: %v", err)
	}
	unscopedAsk := base
	unscopedAsk.PermissionMode = domain.RunExecutionPermissionAsk
	unscopedAsk.Generation = unscopedAsk.Fingerprint()
	if err := unscopedAsk.Validate(); err == nil {
		t.Fatal("unscoped ask authority accepted")
	}
	full := scoped
	full.PermissionMode = domain.RunExecutionPermissionFullAccess
	full.Generation = full.Fingerprint()
	if err := full.Validate(); err == nil || !strings.Contains(err.Error(), "scope binding") {
		t.Fatalf("scoped Full authority accepted: %v", err)
	}
	tampered := scoped
	tampered.ScopeFingerprint = strings.Repeat("0", 64)
	tampered.Generation = tampered.Fingerprint()
	if err := tampered.Validate(); err == nil || !strings.Contains(err.Error(), "declared origins") {
		t.Fatalf("tampered scope fingerprint accepted: %v", err)
	}
	missingFingerprint := scoped
	missingFingerprint.ScopeFingerprint = ""
	missingFingerprint.Generation = missingFingerprint.Fingerprint()
	if err := missingFingerprint.Validate(); err == nil {
		t.Fatal("origins without a scope fingerprint accepted")
	}
	widened := scoped
	widened.DeclaredOrigins = append(append([]string(nil), scoped.DeclaredOrigins...), "https://other.test")
	widened.Generation = widened.Fingerprint()
	if err := widened.Validate(); err == nil || !strings.Contains(err.Error(), "declared origins") {
		t.Fatalf("widened origin set accepted: %v", err)
	}
	if scoped.Fingerprint() == base.Fingerprint() {
		t.Fatal("the declared scope must enter the authority fingerprint")
	}
	other := scoped
	other.DeclaredOrigins = []string{"https://example.com"}
	if scoped.Equal(other) || !scoped.Equal(scoped) {
		t.Fatal("authority equality ignores the declared scope")
	}
	encoded, err := json.Marshal(scoped)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := DecodeAgentBrowserAuthority(encoded)
	if err != nil || !decoded.Equal(scoped) {
		t.Fatalf("scoped authority decode %v %+v", err, decoded)
	}
}
