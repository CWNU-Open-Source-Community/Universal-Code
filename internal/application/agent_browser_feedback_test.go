package application

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestAgentBrowserPreviewDoesNotGrantAccessOrLeakResolutionErrors(t *testing.T) {
	for _, scenario := range []string{"unsupported", "read failed", "nonlocal", "lease lost", "network revoked"} {
		t.Run(scenario, func(t *testing.T) {
			service, st, runtime, runner, turn := newAgentBrowserFixture(t)
			if scenario != "unsupported" {
				service.options.ResolveWorkspacePreview = func(context.Context, toolgateway.AgentBrowserCallAuthority, string, *toolgateway.AgentBrowserViewport) (string, error) {
					switch scenario {
					case "read failed":
						return "", errors.New(`cannot open C:\private-local\index.html`)
					case "nonlocal":
						return "https://example.org/private-local", nil
					case "lease lost":
						st.lease.Generation++
					case "network revoked":
						st.base.run.Config.BrowserNetworkAccess = domain.BrowserNetworkOff
					}
					return "http://127.0.0.1:8181/", nil
				}
			}
			call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserNavigateTool, `{"version":"browser_navigate.v2","workspace_path":"index.html"}`)
			waiting, err := runAgentBrowserFixtureCall(t, runner, turn, call)
			result := st.calls[call.CallID]
			if err != nil || waiting || result.Status != domain.SupervisorToolFailed || len(runtime.actions) != 0 || strings.Contains(result.ResultJSON, "private-local") {
				t.Fatalf("unsafe local preview: %+v actions=%v err=%v", result, runtime.actions, err)
			}
			if scenario == "unsupported" && (!strings.Contains(result.ResultJSON, "browser_preview_unavailable") || runtime.status.SessionID != "") {
				t.Fatalf("unsupported preview launched a browser or gave no recovery: %+v", result)
			}
		})
	}
}

func TestAgentBrowserRestrictedRootCannotStartWorkspacePreview(t *testing.T) {
	for _, access := range []domain.BrowserNetworkAccess{"", domain.BrowserNetworkRestricted} {
		t.Run("access="+string(access), func(t *testing.T) {
			service, st, _, supervisor, turn := newAgentBrowserFixture(t)
			attached, _ := sharedBrowserTestProvider(t, service)
			st.base.executionPermission.Mode = domain.RunExecutionPermissionAsk
			st.base.run.Config.BrowserOrigins = []string{"https://example.org"}
			st.base.run.Config.BrowserNetworkAccess = access
			if access != "" {
				st.base.run.Config.BrowserNetworkRevision = 1
			}
			turn.Run = st.base.run
			service.options.ResolveWorkspacePreview = func(context.Context, toolgateway.AgentBrowserCallAuthority, string, *toolgateway.AgentBrowserViewport) (string, error) {
				t.Fatal("restricted session read a workspace preview")
				return "", nil
			}
			status := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserStatusTool, `{"version":"browser_status.v2"}`)
			waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, status)
			var envelope supervisorToolResultEnvelope
			var view AgentBrowserView
			if err != nil || waiting || json.Unmarshal([]byte(st.calls[status.CallID].ResultJSON), &envelope) != nil || json.Unmarshal([]byte(envelope.Stdout), &view) != nil {
				t.Fatalf("missing restricted browser status: %+v %v", st.calls[status.CallID], err)
			}
			c := view.Capabilities
			if !c.Available || c.WorkspacePreview || len(c.DeclaredOrigins) != 1 || c.DeclaredOrigins[0] != "https://example.org:443" {
				t.Fatalf("restricted capabilities: %+v", c)
			}
			call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserNavigateTool, `{"version":"browser_navigate.v2","workspace_path":"preview.html"}`)
			waiting, err = runAgentBrowserFixtureCall(t, supervisor, turn, call)
			result := st.calls[call.CallID]
			if err != nil || waiting || result.Status != domain.SupervisorToolFailed || attached.Load() != 0 || !strings.Contains(result.ResultJSON, "browser_preview_unavailable") {
				t.Fatalf("restricted preview attached a page or missed the refusal: %+v %v", result, err)
			}
		})
	}
}

func TestAgentBrowserWorkerCannotUseRootPreviewCapabilities(t *testing.T) {
	service, _, _, _, _ := newAgentBrowserFixture(t)
	sharedBrowserTestProvider(t, service)
	service.options.ResolveWorkspacePreview = func(context.Context, toolgateway.AgentBrowserCallAuthority, string, *toolgateway.AgentBrowserViewport) (string, error) {
		t.Fatal("worker resolved root preview")
		return "", nil
	}
	a := toolgateway.AgentBrowserCallAuthority{Role: domain.AgentRoleSpecialist, Surface: domain.ExecutionSurfaceCode, WorkspaceID: "workspace", DeclaredOrigins: []string{"http://127.0.0.1:8000"}}
	c := service.browserCapabilities(a, true)
	if service.CheckWorkspacePreview(t.Context(), a) == nil || c.WorkspacePreview || c.ViewportMode != browserruntime.AgentBrowserIsolatedViewport || len(c.DeclaredOrigins) != 1 || c.DeclaredOrigins[0] != a.DeclaredOrigins[0] {
		t.Fatalf("worker inherited root capabilities: %+v", c)
	}
	a.DeclaredOrigins = nil
	if service.browserCapabilities(a, true).WorkspacePreview {
		t.Fatal("unscoped worker inherited root preview access")
	}
	a.Role, a.Surface = domain.AgentRoleRoot, domain.ExecutionSurfaceCyber
	if service.browserCapabilities(a, true).WorkspacePreview {
		t.Fatal("preview bypassed the workspace_read surface restriction")
	}
}

func TestAgentBrowserUnavailableServiceReportsRecoveryBeforeNavigation(t *testing.T) {
	service, st, runtime, supervisor, turn := newAgentBrowserFixture(t)
	call := agentBrowserFixtureCall(t, service, st, toolgateway.BrowserNavigateTool, `{"version":"browser_navigate.v2","url":"http://127.0.0.1:34567/","service_job_id":"job-service"}`)
	waiting, err := runAgentBrowserFixtureCall(t, supervisor, turn, call)
	result := st.calls[call.CallID]
	if err != nil || waiting || result.Status != domain.SupervisorToolFailed || len(runtime.actions) != 0 ||
		!strings.Contains(result.ResultJSON, "browser_service_unavailable") || !strings.Contains(result.ResultJSON, "service_job_id") {
		t.Fatalf("missing readiness failure or started browser: %+v %v", result, err)
	}
}

func TestAgentBrowserDiagnosticsUseSafeActionsOnly(t *testing.T) {
	for _, tc := range []struct {
		err            error
		reason, action string
	}{
		{browserruntime.ErrAgentBrowserTargetChanged, "browser_target_changed", "browser_snapshot"},
		{browserruntime.ErrAgentBrowserScreenshotUnavailable, "browser_screenshot_unavailable", "browser_snapshot"},
		{browserruntime.ErrAgentBrowserNavigationFailed, "browser_navigation_failed", "readiness"},
		{browserruntime.ErrAgentBrowserWaitingUser, "browser_waiting_user", "dialog"},
		{browserruntime.ErrAgentBrowserClosed, "browser_session_closed", "browser_status"},
		{&browserruntime.AgentBrowserScopeError{Code: browserruntime.AgentBrowserScopeLeftOrigins, Origin: "https://private-local@example.org/private-local?q=private-local"}, "browser_navigation_left_declared_origins", "https://example.org"},
		{errors.New(`native failure C:\private-local\report.html`), "browser_action_failed", "browser_status"},
	} {
		err := normalizeAgentBrowserActionError(tc.err)
		if !errors.Is(err, tc.err) || apperror.CodeOf(err) != apperror.CodeFailedPrecondition ||
			strings.Contains(err.Error(), "private-local") || !strings.Contains(err.Error(), tc.action) ||
			agentBrowserFailureReason(string(apperror.CodeOf(err)), err.Error()) != tc.reason {
			t.Fatalf("unsafe or unhelpful diagnostic for %s: %v", tc.reason, err)
		}
	}
}
