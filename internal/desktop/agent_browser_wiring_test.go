package desktop

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/credential"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/httpapi"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
)

func TestControlPlaneWiresOrdinaryAgentBrowserIntoModelRequests(t *testing.T) {
	const model = "agent-browser-wiring-model"
	const providerSecret = "desktop-agent-browser-wiring-secret"
	qualificationFixture := &anthropicHarnessFixture{}

	var requestMu sync.Mutex
	modelRequests := make([]desktopSourceWiringRequest, 0, 2)
	provider := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.URL.Path != "/v1/messages" || request.Method != http.MethodPost {
			t.Errorf("unexpected Provider request %s %s", request.Method, request.URL.Path)
			writer.WriteHeader(http.StatusNotFound)
			return
		}
		if request.Header.Get("x-api-key") != providerSecret ||
			request.Header.Get("Accept") != "text/event-stream" {
			t.Errorf("Provider request omitted its credential or streaming contract")
			writer.WriteHeader(http.StatusUnauthorized)
			return
		}
		raw, err := io.ReadAll(io.LimitReader(request.Body, 256*1024))
		if err != nil {
			t.Errorf("read Provider request: %v", err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		var captured desktopSourceWiringRequest
		if err := json.Unmarshal(raw, &captured); err != nil || !captured.Stream || captured.Model != model {
			t.Errorf("invalid Provider request body: %s err=%v", string(raw), err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		phase, nonce, err := qualificationFixture.phase(raw)
		if err != nil {
			t.Error(err)
			writer.WriteHeader(http.StatusBadRequest)
			return
		}
		switch phase {
		case "tool_result":
			writeAnthropicTextSSE(t, writer, model, fmt.Sprintf(
				`{"version":"model_harness_probe.v1","status":"ok","nonce":"%s"}`, nonce))
		case "tool_call":
			writeAnthropicToolSSE(t, writer, model, nonce)
		default:
			requestMu.Lock()
			modelRequests = append(modelRequests, captured)
			requestMu.Unlock()
			writeAnthropicTextSSE(t, writer, model,
				`{"version":"root_lifecycle.v1","action":"finish","message":"browser wiring observed","summary":"operator request completed"}`)
		}
	}))
	defer provider.Close()

	t.Setenv("UNIVERSAL_CODE_ANTHROPIC_API_KEY", providerSecret)
	t.Setenv("UNIVERSAL_CODE_ANTHROPIC_BASE_URL", provider.URL)
	t.Setenv("UNIVERSAL_CODE_ANTHROPIC_MODEL", model)
	permissionCapabilities := domain.ExecutionPermissionRuntimeCapabilities{
		OperatorApprovalEnabled: true,
		DangerFullAccessEnabled: true,
		RuntimeAuthority:        domain.NewExecutionPermissionRuntimeAuthority(),
	}
	planeConfig := ControlPlaneConfig{
		DatabasePath: filepath.Join(t.TempDir(), "agent-browser-wiring.db"),
		ReadToken:    desktopControlPlaneTestToken, ControlToken: desktopControlPlaneControlToken,
		RunCreationEnabled: true, RunControlEnabled: true, SessionMessageEnabled: true,
		RunLifecycleEnabled: true, RunExecutionEnabled: true, ModelControlEnabled: true,
		ExecutionPermissionControlEnabled: true,
		ExecutionPermissionCapabilities:   permissionCapabilities,
		CredentialStore:                   credential.NewMemoryStore(),
		AppVersion:                        "desktop-agent-browser-wiring-test",
	}
	plane, err := OpenControlPlane(planeConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer plane.Close()

	workspace, err := plane.RegisterWorkspaceDirectory(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	harness := desktopControlRequest(plane.Handler(), http.MethodPost,
		httpapi.ModelHarnessQualificationPath, "desktop-agent-browser-harness-0001",
		fmt.Sprintf(`{"version":%q,"provider":"anthropic","model":%q,"confirm_qualification":true}`,
			modelregistry.HarnessQualificationProtocolVersion, model))
	if harness.Code != http.StatusAccepted {
		t.Fatalf("Harness qualification status=%d body=%s", harness.Code, harness.Body.String())
	}
	var qualification httpapi.ModelHarnessQualificationView
	decodeDesktopControlData(t, harness, &qualification)
	if qualification.Status != modelregistry.HarnessDiagnosticQualified || !qualification.Harness.RootEligible || qualification.ModelCalls != 2 || qualification.SyntheticToolCalls != 1 {
		t.Fatalf("Harness qualification did not verify exactly one paired tool exchange: %#v", qualification)
	}
	route := desktopControlRequest(plane.Handler(), http.MethodPost,
		"/api/v1/models/routes/code", "desktop-agent-browser-route-0001",
		fmt.Sprintf(`{"version":%q,"provider":"anthropic","model":%q}`,
			modelregistry.RouteControlProtocolVersion, model))
	if route.Code != http.StatusAccepted {
		t.Fatalf("route selection status=%d body=%s", route.Code, route.Body.String())
	}

	fullThread := createDesktopSourceWiringThread(t, plane, workspace.ID,
		"Full ordinary browser wiring", "desktop-agent-browser-full-thread-0001")
	permission := desktopControlRequest(plane.Handler(), http.MethodPost,
		"/api/v1/threads/"+fullThread.Thread.ID+"/execution-permission",
		"desktop-agent-browser-full-permission-0001",
		`{"mode":"full","reason":"inspect ordinary browser tools","confirm_full":true}`)
	if permission.Code != http.StatusAccepted {
		t.Fatalf("Full selection status=%d body=%s", permission.Code, permission.Body.String())
	}
	assertDesktopCurrentApproval(t, plane, permissionCapabilities, fullThread.Run.ID, domain.RunExecutionPermissionFull)
	if runtime.GOOS != "windows" {
		// Other hosts keep their existing explicit network selection flow.
		network := desktopControlRequest(plane.Handler(), http.MethodPut,
			"/api/v1/runs/"+fullThread.Run.ID+"/browser-network", "desktop-agent-browser-network-0001",
			`{"version":"browser_network_access.v1","expected_revision":1,"browser_network_access":"internet"}`)
		if network.Code != http.StatusOK {
			t.Fatalf("browser network selection status=%d body=%s", network.Code, network.Body.String())
		}
	}
	completeDesktopSourceWiringTurn(t, plane, fullThread,
		"Inspect the ordinary browser tools available to this Run",
		"desktop-agent-browser-full-turn-0001")

	restrictedThread := createDesktopSourceWiringThread(t, plane, workspace.ID,
		"Ask ordinary browser boundary", "desktop-agent-browser-restricted-thread-0001")
	assertDesktopCurrentApproval(t, plane, permissionCapabilities, restrictedThread.Run.ID, domain.RunExecutionPermissionAsk)
	completeDesktopSourceWiringTurn(t, plane, restrictedThread,
		"Inspect tools without elevated execution permission",
		"desktop-agent-browser-restricted-turn-0001")
	profile, err := plane.stateStore.GetRunExecutionProfile(t.Context(), restrictedThread.Run.ID)
	wantProfile := domain.RunExecutionProfilePreview
	if runtime.GOOS == "windows" {
		wantProfile = domain.RunExecutionProfileLocal
	}
	if err != nil || profile.Profile != wantProfile {
		t.Fatalf("ordinary chat default execution profile=%+v err=%v", profile, err)
	}
	// Between replies there is no outstanding model dispatch. Full must
	// take effect immediately without replacing the chat's current Run.
	path := "/api/v1/threads/" + restrictedThread.Thread.ID + "/execution-permission"
	confirmed := desktopControlRequest(plane.Handler(), http.MethodPost, path,
		"desktop-agent-browser-after-reply-full",
		`{"mode":"full","reason":"explicit Full after the first reply","confirm_full":true}`)
	if confirmed.Code != http.StatusAccepted {
		t.Fatalf("post-reply Full selection status=%d body=%s", confirmed.Code, confirmed.Body.String())
	}
	var applied httpapi.ThreadExecutionPermissionControlView
	decodeDesktopControlData(t, confirmed, &applied)
	if applied.CurrentRunID != restrictedThread.Run.ID || applied.CurrentRunEffect != "applied" ||
		!applied.ExecutionPermission.AppliesToCurrentRun || applied.ExecutionPermission.FullActivation != "active" ||
		applied.CurrentRunFullActivation != "active" || !applied.CurrentRunSynchronized || applied.CurrentRunMode != "full" {
		t.Fatalf("confirmed Full did not take effect on the current Run: %+v", applied)
	}
	assertDesktopCurrentApproval(t, plane, permissionCapabilities, restrictedThread.Run.ID, domain.RunExecutionPermissionFull)
	var refreshed httpapi.ThreadExecutionPermissionControlView
	decodeDesktopControlData(t, desktopAPIRequest(plane.Handler(), path), &refreshed)
	if refreshed.CurrentRunID != restrictedThread.Run.ID || refreshed.CurrentRunFullActivation != "active" || refreshed.ExecutionPermission.FullActivation != "active" || !refreshed.CurrentRunSynchronized || refreshed.CurrentRunMode != "full" {
		t.Fatalf("permission refresh lost the current activation: %+v", refreshed)
	}
	nextResponse := desktopControlRequest(plane.Handler(), http.MethodPost,
		"/api/v1/threads/"+restrictedThread.Thread.ID+"/turns", "desktop-agent-browser-after-full-turn",
		`{"version":"thread_message_submission.v1","content":"Continue with the explicitly confirmed Full preference"}`)
	if nextResponse.Code != http.StatusAccepted {
		t.Fatalf("post-confirmation turn status=%d body=%s", nextResponse.Code, nextResponse.Body.String())
	}
	var next httpapi.ThreadMessageControlView
	decodeDesktopControlData(t, nextResponse, &next)
	if next.RunID != restrictedThread.Run.ID || !next.ModelCalled || !next.ExecutionStarted {
		t.Fatalf("Full on the current Run did not execute the next real desktop input: %+v", next)
	}
	assertDesktopCurrentApproval(t, plane, permissionCapabilities, next.RunID, domain.RunExecutionPermissionFull)
	profile, err = plane.stateStore.GetRunExecutionProfile(t.Context(), next.RunID)
	if err != nil || profile.Profile != wantProfile {
		t.Fatalf("Full confirmation changed the default execution profile: %+v err=%v", profile, err)
	}
	var bound httpapi.ThreadExecutionPermissionControlView
	decodeDesktopControlData(t, desktopAPIRequest(plane.Handler(), path), &bound)
	if bound.CurrentRunID != restrictedThread.Run.ID || bound.CurrentRunFullActivation != "active" || bound.ExecutionPermission.FullActivation != "active" || !bound.CurrentRunSynchronized || bound.CurrentRunMode != "full" {
		t.Fatalf("Full on the current Run did not bind the same desktop authority: %+v", bound)
	}

	requestMu.Lock()
	captured := append([]desktopSourceWiringRequest(nil), modelRequests...)
	requestMu.Unlock()
	if len(captured) != 3 {
		t.Fatalf("Supervisor model request count=%d, want Full, Ask and confirmed Full", len(captured))
	}
	fullTools := desktopSourceWiringToolsByName(captured[0].Tools)
	restrictedTools := desktopSourceWiringToolsByName(captured[1].Tools)
	updatedTools := desktopSourceWiringToolsByName(captured[2].Tools)
	for _, name := range []string{"workspace_read", "workspace_list", "workspace_grep", "workspace_change", "workspace_apply"} {
		if _, found := updatedTools[name]; !found {
			t.Fatalf("confirmed Full omitted %s: %v", name, desktopSourceWiringToolNames(captured[2].Tools))
		}
	}
	if _, found := updatedTools["command_runtime"]; found != (runtime.GOOS == "windows") {
		t.Fatalf("ordinary desktop command schema available=%t profile=%s", found, profile.Profile)
	}
	for _, name := range []string{"browser_navigate", "browser_scroll", "browser_key", "browser_upload"} {
		_, fullFound := fullTools[name]
		_, restrictedFound := restrictedTools[name]
		if browserruntime.AgentBrowserPlatformAvailable() && !fullFound {
			t.Fatalf("native Full Provider tools omitted %s: %v", name,
				desktopSourceWiringToolNames(captured[0].Tools))
		}
		if !browserruntime.AgentBrowserPlatformAvailable() && fullFound {
			t.Fatalf("host without an adapter advertised ordinary browser tool %s", name)
		}
		wantDefaultBrowser := runtime.GOOS == "windows" && browserruntime.AgentBrowserPlatformAvailable()
		if restrictedFound != wantDefaultBrowser {
			t.Fatalf("Ask browser tool %s available=%t: %v", name, restrictedFound,
				desktopSourceWiringToolNames(captured[1].Tools))
		}
		if _, found := updatedTools[name]; found != wantDefaultBrowser {
			t.Fatalf("confirmed Full browser tool %s available=%t", name, found)
		}
	}
	if !browserruntime.AgentBrowserPlatformAvailable() {
		return
	}

	statusResponse := desktopAPIRequest(plane.Handler(),
		"/api/v1/runs/"+fullThread.Run.ID+"/agent-browser")
	if statusResponse.Code != http.StatusOK {
		t.Fatalf("Agent browser status=%d body=%s", statusResponse.Code, statusResponse.Body.String())
	}
	var status httpapi.AgentBrowserStatusView
	decodeDesktopControlData(t, statusResponse, &status)
	if status.SessionID == "" || status.State != "idle" {
		t.Fatalf("model request did not create an observable idle Agent browser session: %#v", status)
	}
	closedResponse := desktopControlRequest(plane.Handler(), http.MethodPost,
		"/api/v1/runs/"+fullThread.Run.ID+"/agent-browser/close",
		"desktop-agent-browser-close-0001",
		fmt.Sprintf(`{"version":"agent_browser_close.v1","session_id":%q}`, status.SessionID))
	if closedResponse.Code != http.StatusOK {
		t.Fatalf("Agent browser close status=%d body=%s", closedResponse.Code, closedResponse.Body.String())
	}
	var closed httpapi.AgentBrowserStatusView
	decodeDesktopControlData(t, closedResponse, &closed)
	if closed.State != "closed" || !closed.TreeReaped || !closed.ProfileRemoved || closed.CleanupPending {
		t.Fatalf("idle Agent browser session did not close cleanly: %#v", closed)
	}
	if err := plane.Close(); err != nil {
		t.Fatal(err)
	}
	planeConfig.ExecutionPermissionCapabilities.RuntimeAuthority = domain.NewExecutionPermissionRuntimeAuthority()
	reopened, err := OpenControlPlane(planeConfig)
	if err != nil {
		t.Fatal(err)
	}
	defer reopened.Close()
	var cold httpapi.ThreadExecutionPermissionControlView
	decodeDesktopControlData(t, desktopAPIRequest(reopened.Handler(), path), &cold)
	if cold.ExecutionPermission.FullActivation != "inactive" {
		t.Fatal("reopened desktop restored Full without explicit confirmation")
	}
	confirmed = desktopControlRequest(reopened.Handler(), http.MethodPost, path,
		"desktop-agent-browser-cold-full-reconfirmation",
		`{"mode":"full","reason":"explicit Full after desktop restart","confirm_full":true}`)
	if confirmed.Code != http.StatusAccepted {
		t.Fatalf("reopened Full confirmation status=%d body=%s", confirmed.Code, confirmed.Body.String())
	}
	decodeDesktopControlData(t, confirmed, &refreshed)
	if refreshed.ExecutionPermission.FullActivation != "active" || !refreshed.CurrentRunSynchronized {
		t.Fatalf("reopened Full did not require and accept reconfirmation: %+v", refreshed)
	}
	nextResponse = desktopControlRequest(reopened.Handler(), http.MethodPost,
		"/api/v1/threads/"+restrictedThread.Thread.ID+"/turns", "desktop-agent-browser-cold-full-turn",
		`{"version":"thread_message_submission.v1","content":"Continue after the explicit cold-process confirmation"}`)
	if nextResponse.Code != http.StatusAccepted {
		t.Fatalf("reopened Full turn status=%d body=%s", nextResponse.Code, nextResponse.Body.String())
	}
	decodeDesktopControlData(t, nextResponse, &next)
	if !next.ModelCalled {
		t.Fatal("reconfirmed desktop never reached the model")
	}
	assertDesktopCurrentApproval(t, reopened, planeConfig.ExecutionPermissionCapabilities, next.RunID, domain.RunExecutionPermissionFull)
}
