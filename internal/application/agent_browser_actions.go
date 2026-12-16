package application

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/imageattachment"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type agentBrowserPointerRuntime interface {
	ClickPoint(context.Context, browserruntime.AgentBrowserPoint) (browserruntime.AgentBrowserInteraction, error)
	MovePointer(context.Context, browserruntime.AgentBrowserPoint) (browserruntime.AgentBrowserInteraction, error)
}

func (s *AgentBrowserService) ExecuteAgentBrowserAction(ctx context.Context, scope toolgateway.AgentBrowserExecutionScope, name toolgateway.ToolName, raw json.RawMessage) (toolgateway.BrowserActionExecutionResult, error) {
	a := scope.Authority
	if e := a.Validate(); e != nil {
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	canonical, e := toolgateway.NormalizeAgentBrowserPayload(name, raw)
	if e != nil {
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	var p toolgateway.AgentBrowserPayload
	_ = json.Unmarshal(canonical, &p)
	if e = s.check(ctx, a); e != nil {
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	// Direct gateway calls also require the durable call, its started marker and
	// exact sensitive decision. A model cannot manufacture this scope.
	if e = s.checkDurableDispatch(ctx, scope, canonical); e != nil {
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	s.mu.Lock()
	slot := s.slots[agentBrowserSlotKey(a)]
	s.mu.Unlock()
	if slot == nil {
		return toolgateway.BrowserActionExecutionResult{}, agentBrowserUnavailable("browser session is unavailable")
	}
	if err := slot.lockAction(ctx); err != nil {
		return toolgateway.BrowserActionExecutionResult{}, err
	}
	defer slot.unlockAction()
	if e = s.check(ctx, a); e != nil {
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	if e = s.checkDurableDispatch(ctx, scope, canonical); e != nil {
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	callID := scope.Call.SupervisorToolCallID
	if scope.Call.SpecialistToolCallID != "" {
		callID = scope.Call.SpecialistToolCallID
	}
	consumedID := callID
	if scope.Call.SpecialistToolCallID != "" {
		consumedID = a.AgentAttemptID + "\x00" + callID
	}
	if slot.consumed[consumedID] {
		return toolgateway.BrowserActionExecutionResult{}, agentBrowserUnavailable("outcome_unknown: this browser call was already dispatched; do not repeat")
	}
	slot.consumed[consumedID] = true
	workspacePreview := name == toolgateway.BrowserNavigateTool && p.WorkspacePath != ""
	// A workspace preview address identifies a past receipt, not a service.
	// Reject replays before any readiness probe or native page attachment.
	if name == toolgateway.BrowserNavigateTool && !workspacePreview && browserruntime.IsWorkspacePreviewURL(p.URL) {
		return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_preview_url_expired", nil)
	}
	if workspacePreview && !s.canPreviewWorkspace(a) {
		return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_preview_unavailable", nil)
	}
	var readiness *runner.CommandServiceReadiness
	if p.ServiceJobID != "" {
		if s.options.ServiceReadiness == nil {
			return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_service_unavailable", nil)
		}
		observed, err := s.options.ServiceReadiness.CheckAgentBrowserService(ctx, a, p.ServiceJobID, p.URL)
		if err != nil {
			return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_service_unavailable", err)
		}
		if err = s.check(ctx, a); err != nil {
			return toolgateway.BrowserActionExecutionResult{}, err
		}
		readiness = &observed
		if !observed.Verified || observed.State != "ready" {
			encoded, err := json.Marshal(struct {
				Service   *runner.CommandServiceReadiness `json:"service"`
				Navigated bool                            `json:"navigated"`
			}{readiness, false})
			return toolgateway.BrowserActionExecutionResult{Content: string(encoded)}, err
		}
	}
	s.mu.Lock()
	if s.closed || slot.closed || s.slots[agentBrowserSlotKey(a)] != slot {
		s.mu.Unlock()
		return toolgateway.BrowserActionExecutionResult{}, agentBrowserUnavailable("browser session retired before dispatch; original authority cannot be rebound")
	}
	r := slot.runtime
	shared := s.options.SharedPage != nil && a.Role == domain.AgentRoleRoot
	start := name == toolgateway.BrowserNavigateTool || (shared && name != toolgateway.BrowserStatusTool)
	if r == nil && start {
		slot.view.State = "starting"
		slot.launchAttempted = true
	}
	s.mu.Unlock()
	if r == nil && start {
		r, e = s.startRuntime(ctx, a, slot)
		if e == nil {
			s.mu.Lock()
			slot.runtime = r
			s.mu.Unlock()
			go s.observeRuntimeDone(slot, r)
			e = s.check(ctx, a)
		}
		if e != nil {
			if r != nil {
				r.Cancel()
			}
			s.mu.Lock()
			failure := slot.failStartLocked(e)
			s.mu.Unlock()
			return toolgateway.BrowserActionExecutionResult{}, failure
		}
	}
	if r == nil && name != toolgateway.BrowserStatusTool {
		return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_navigation_required", nil)
	}
	if p.Sensitive != nil {
		if r == nil || r.Status().DocumentEpoch != p.Sensitive.DocumentEpoch || r.Status().CanonicalURL != p.Sensitive.Target {
			return toolgateway.BrowserActionExecutionResult{}, agentBrowserUnavailable("approved browser document changed; obtain a new snapshot and approval")
		}
	}
	if r != nil {
		stop := context.AfterFunc(ctx, r.Cancel)
		defer stop()
	}
	s.mu.Lock()
	slot.view.LastAction = string(name)
	slot.view.UpdatedAt = time.Now().UTC()
	s.mu.Unlock()
	var value any
	metadata := map[string]string{"untrusted_output": "true", "agent_browser_session_id": a.BrowserSessionID, "manager_boot_id": a.ManagerBootID}
	if p.Target != nil {
		resolver, ok := r.(agentBrowserSnapshotTargetResolver)
		if !ok {
			return toolgateway.BrowserActionExecutionResult{}, agentBrowserUnavailable("this owned browser does not support exact snapshot targets")
		}
		p.ElementRef, e = resolver.ResolveSnapshotTarget(ctx, p.SnapshotID, p.Target.Name, p.Target.Role)
		if e != nil {
			return toolgateway.BrowserActionExecutionResult{}, normalizeAgentBrowserActionError(e)
		}
	}
	switch name {
	case toolgateway.BrowserStatusTool:
		s.mu.Lock()
		// Project the exact checked slot, including worker-owned sessions. A
		// Run-level status lookup would incorrectly return the root page.
		view := s.projectSlotLocked(slot)
		view.Capabilities = s.browserCapabilities(a, r == nil)
		value = view
		s.mu.Unlock()
	case toolgateway.BrowserNavigateTool:
		if workspacePreview {
			// Keep the durable request bound to the original relative path.
			// Only the host may resolve it to a temporary loopback destination.
			if err := s.checkDurableDispatch(ctx, scope, canonical); err != nil {
				return toolgateway.BrowserActionExecutionResult{}, err
			}
			previewCtx, stopPreview := context.WithCancel(ctx)
			defer stopPreview()
			var frameSize *toolgateway.AgentBrowserViewport
			if shared && p.Viewport != nil {
				size := *p.Viewport
				frameSize = &size
			}
			target, err := s.options.ResolveWorkspacePreview(previewCtx, a, p.WorkspacePath, frameSize)
			if err != nil {
				return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_preview_failed", err)
			}
			var ok bool
			if p.URL, ok = runner.CanonicalCommandServiceURL(target); !ok {
				return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_preview_failed", nil)
			}
		}
		if p.ServiceJobID != "" {
			// Browser startup may take seconds. Recheck the owned service at the
			// actual navigation boundary rather than relying on its earlier probe.
			observed, err := s.options.ServiceReadiness.CheckAgentBrowserService(ctx, a, p.ServiceJobID, p.URL)
			if err != nil {
				return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_service_unavailable", err)
			}
			readiness = &observed
			if !observed.Verified || observed.State != "ready" {
				encoded, err := json.Marshal(struct {
					Service   *runner.CommandServiceReadiness `json:"service"`
					Navigated bool                            `json:"navigated"`
				}{readiness, false})
				return toolgateway.BrowserActionExecutionResult{Content: string(encoded)}, err
			}
		}
		// Probing the service or reading a preview file can take time. Do
		// not let an expired lease or superseded approval reach navigation.
		if err := s.check(ctx, a); err != nil {
			return toolgateway.BrowserActionExecutionResult{}, err
		}
		if err := s.checkDurableDispatch(ctx, scope, canonical); err != nil {
			return toolgateway.BrowserActionExecutionResult{}, err
		}
		if workspacePreview {
			navigator, ok := r.(agentBrowserWorkspaceNavigator)
			if !ok {
				return toolgateway.BrowserActionExecutionResult{}, agentBrowserActionFailure("browser_preview_unavailable", nil)
			}
			var viewport *browserruntime.AgentBrowserViewport
			if p.Viewport != nil {
				viewport = &browserruntime.AgentBrowserViewport{Width: p.Viewport.Width, Height: p.Viewport.Height}
			}
			value, e = navigator.NavigateWorkspacePreview(ctx, p.URL, viewport)
		} else if p.Viewport == nil {
			value, e = r.Navigate(ctx, p.URL)
		} else if navigator, ok := r.(agentBrowserViewportNavigator); ok {
			value, e = navigator.NavigateWithViewport(ctx, p.URL, browserruntime.AgentBrowserViewport{Width: p.Viewport.Width, Height: p.Viewport.Height})
		} else {
			e = errAgentBrowserViewportUnsupported
		}
		if e == nil && (readiness != nil || workspacePreview) {
			navigation, ok := value.(browserruntime.AgentBrowserNavigation)
			requested, _ := url.Parse(p.URL)
			observed, parseErr := url.Parse(navigation.CanonicalURL)
			if !ok || parseErr != nil || observed.Scheme != requested.Scheme || observed.Hostname() != requested.Hostname() || agentBrowserOriginPort(observed) != agentBrowserOriginPort(requested) {
				e = errAgentBrowserPreviewOriginChanged
			} else if readiness != nil {
				value = struct {
					browserruntime.AgentBrowserNavigation
					Service   *runner.CommandServiceReadiness `json:"service"`
					Navigated bool                            `json:"navigated"`
				}{navigation, readiness, true}
			}
		}
	case toolgateway.BrowserSnapshotTool:
		var snapshot browserruntime.AgentBrowserSnapshot
		snapshot, e = r.Snapshot(ctx)
		value = snapshot
		if e == nil {
			s.mu.Lock()
			slot.view.Title = snapshot.Title
			slot.titleEpoch = snapshot.DocumentEpoch
			slot.titleURL = snapshot.CanonicalURL
			s.mu.Unlock()
		}
	case toolgateway.BrowserClickTool, toolgateway.BrowserMoveTool:
		if p.Point != nil {
			pointer, ok := r.(agentBrowserPointerRuntime)
			if !ok {
				return toolgateway.BrowserActionExecutionResult{}, agentBrowserUnavailable("browser coordinate input is unavailable")
			}
			point := browserruntime.AgentBrowserPoint{X: p.Point.X, Y: p.Point.Y, DocumentEpoch: p.Point.DocumentEpoch, Viewport: browserruntime.AgentBrowserViewport{Width: p.Point.Viewport.Width, Height: p.Point.Viewport.Height}}
			if name == toolgateway.BrowserMoveTool {
				value, e = pointer.MovePointer(ctx, point)
			} else {
				value, e = pointer.ClickPoint(ctx, point)
			}
		} else {
			value, e = r.Click(ctx, p.SnapshotID, p.ElementRef)
		}
	case toolgateway.BrowserTypeTool:
		value, e = r.Type(ctx, p.SnapshotID, p.ElementRef, p.Value, p.Mode == "replace")
	case toolgateway.BrowserUploadTool:
		var absolutePath string
		absolutePath, e = s.resolveAgentBrowserUpload(ctx, a.WorkspaceID, p.WorkspacePath)
		if e == nil {
			value, e = r.Upload(ctx, p.SnapshotID, p.ElementRef, absolutePath)
		}
	case toolgateway.BrowserScrollTool:
		value, e = r.Scroll(ctx, *p.DeltaX, *p.DeltaY)
	case toolgateway.BrowserKeyTool:
		value, e = r.Key(ctx, p.Key)
	case toolgateway.BrowserScreenshotTool:
		var capture browserruntime.AgentBrowserScreenshot
		capture, e = r.Screenshot(ctx)
		if e == nil {
			var locator string
			locator, e = s.persistAgentBrowserScreenshot(ctx, a.WorkspaceID, a.RunID, scope.Call.OperationKey, capture)
			if e == nil {
				value = struct {
					browserruntime.AgentBrowserScreenshot
					Version  string `json:"version"`
					Artifact string `json:"artifact_locator"`
				}{capture, "browser_screenshot_result.v2", locator}
				metadata["artifact_locator"] = locator
				metadata["artifact_sha256"] = capture.SHA256
				metadata["artifact_bytes"] = fmt.Sprint(capture.Bytes)
				metadata["document_epoch"] = fmt.Sprint(capture.DocumentEpoch)
				metadata["canonical_url"] = capture.CanonicalURL
				s.mu.Lock()
				slot.view.ArtifactLocator = locator
				slot.screenshotEpoch = capture.DocumentEpoch
				slot.screenshotURL = capture.CanonicalURL
				slot.view.ScreenshotSHA256 = capture.SHA256
				slot.view.ScreenshotBytes = capture.Bytes
				if slot.screenshotCalls == nil {
					slot.screenshotCalls = map[string]string{}
				}
				slot.screenshotCalls[locator] = callID
				s.mu.Unlock()
			}
		}
	default:
		e = agentBrowserUnavailable("unsupported Agent browser action")
	}
	if e != nil {
		failure := normalizeAgentBrowserActionError(e)
		s.mu.Lock()
		slot.view.FailureReason = failure.Error()
		slot.view.UpdatedAt = time.Now().UTC()
		s.mu.Unlock()
		return toolgateway.BrowserActionExecutionResult{}, failure
	}
	if e = s.check(ctx, a); e != nil {
		if r != nil {
			r.Cancel()
		}
		return toolgateway.BrowserActionExecutionResult{}, e
	}
	if r != nil {
		status := r.Status()
		s.mu.Lock()
		slot.view.CanonicalURL = status.CanonicalURL
		slot.view.DocumentEpoch = status.DocumentEpoch
		slot.view.Product = status.Product
		slot.view.State = status.State
		slot.view.FailureReason = ""
		slot.view.UpdatedAt = time.Now().UTC()
		s.mu.Unlock()
	}
	encoded, e := json.Marshal(value)
	return toolgateway.BrowserActionExecutionResult{Content: string(encoded), Metadata: metadata}, e
}

func agentBrowserOriginPort(u *url.URL) string {
	if port := u.Port(); port != "" {
		return port
	}
	if u.Scheme == "https" {
		return "443"
	}
	return "80"
}

var (
	errAgentBrowserViewportUnsupported  = errors.New("browser does not support viewport navigation")
	errAgentBrowserPreviewOriginChanged = errors.New("preview navigation left the verified origin")
)

// Keep model recovery and activity details on one allowlist. Native errors may
// contain absolute paths, credentials, page text or other private diagnostics.
type agentBrowserDiagnostic struct {
	next   string
	detail string
}

var agentBrowserDiagnostics = map[string]agentBrowserDiagnostic{
	"outcome_unknown":                          {"The browser action may have taken effect. Do not automatically repeat it. Inspect the current page first.", "操作结果未知，请先检查页面，避免重复操作"},
	"browser_viewport_mismatch":                {"No input was sent. Copy the latest layout.viewport or screenshot.viewport to point.viewport. Never use image_width or image_height there. Convert pixels to CSS with x * viewport.width/image_width and y * viewport.height/image_height.", "视口尺寸不匹配，未发送输入。请使用最新快照或截图的 CSS 视口，并按比例换算截图坐标"},
	"stale_browser_reference":                  {"Obtain a new browser_snapshot before using any refs or coordinates.", "页面或视口已变化，请重新获取快照"},
	"browser_target_changed":                   {"The target changed or is obscured. Inspect browser_snapshot for a current, visible target.", "目标已变化或被遮挡，请重新获取快照"},
	"browser_screenshot_unavailable":           {"Show the browser tab and retry the screenshot, or use browser_snapshot for DOM inspection.", "无法截图，请显示浏览器标签页，或改用页面快照"},
	"browser_navigation_failed":                {"The page failed to load or attempted a download. Check the URL and service readiness before navigating.", "页面加载失败或触发了下载，请检查网址和服务状态"},
	"browser_navigation_required":              {"Use browser_navigate first to open this isolated browser.", "请先导航到目标页面"},
	"browser_viewport_unsupported":             {"Omit viewport and check the observed size with browser_snapshot.", "当前浏览器无法设置视口，请使用实际窗口尺寸"},
	"browser_waiting_user":                     {"Wait for the user to resolve the browser dialog before continuing.", "浏览器正在等待用户处理对话框"},
	"browser_session_closed":                   {"Check browser_status for a current session before continuing.", "浏览器会话已关闭，请检查当前会话"},
	"browser_authority_expired":                {"Check browser_status and obtain a fresh snapshot before proposing another action.", "浏览器授权或页面已变化，请重新确认会话和页面"},
	"browser_service_unavailable":              {"Service ownership or readiness could not be verified. Check service_job_id, the reported URL and current permissions before navigating.", "无法核验服务归属或状态，请检查任务、网址和当前权限"},
	"browser_preview_unavailable":              {"Workspace preview requires a supported Code root session, a registered workspace and no declared-origin restriction. Check browser_status or use workspace_read if available.", "当前会话无法预览工作区文件，请检查浏览器能力和来源限制，或读取源码"},
	"browser_preview_failed":                   {"Check that workspace_path is an available standalone HTML or SVG file inside the workspace. Inspect it with workspace_read.", "预览失败，请检查工作区内的 HTML 或 SVG 文件"},
	"browser_preview_url_expired":              {"Preview URLs are single-use. To reopen the file, use browser_navigate with workspace_path only, omitting url and service_job_id.", "预览地址只能使用一次，请改用 workspace_path 重新打开文件"},
	"browser_preview_origin_changed":           {"The page left the verified preview origin. Do not interact with it. Check the service or file.", "页面已离开核验过的预览来源，请检查服务或文件"},
	"browser_origin_not_declared":              {"Check browser_status and use only an operator-declared origin.", "目标来源不在本次浏览器授权范围内"},
	"browser_navigation_left_declared_origins": {"The page left the declared origins. Return to an allowed page before any input.", "页面已离开授权来源，请返回允许的页面"},
	"browser_origin_resolution_failed":         {"Check the declared host name and its network availability.", "授权来源的域名解析失败"},
	"browser_resolved_address_out_of_scope":    {"Use an allowed origin. The resolved address is outside the network scope.", "目标地址不在浏览器网络授权范围内"},
	"browser_navigation_url_invalid":           {"Use an allowed HTTP(S) URL within the session scope.", "请使用授权范围内的 HTTP(S) 网址"},
	"browser_scope_invalid":                    {"Check browser_status for valid declared origins before navigating.", "浏览器授权来源校验失败"},
	"policy_denied":                            {"The operation was denied. Do not repeat it without authorization.", "当前执行边界未授权此操作"},
	"deadline_exceeded":                        {"The action timed out. Check browser_status and the current page. Do not automatically repeat an input.", "操作超时，请先确认页面状态，避免重复操作"},
	"browser_action_failed":                    {"Check browser_status and inspect the current page before deciding how to continue.", "浏览器操作失败，请检查当前会话和页面"},
}

func agentBrowserActionFailure(reason string, err error) error {
	return apperror.Wrap(apperror.CodeFailedPrecondition, reason+": "+agentBrowserDiagnostics[reason].next, err)
}

// Only a fixed diagnostic identifier may cross a historical or UI boundary.
// Preserve the original transport code and sealed result for exact readback.
func agentBrowserFailureReason(code, message string) string {
	reason := strings.ToLower(code)
	switch reason {
	case "failed_precondition":
		reason, _, _ = strings.Cut(message, ":")
	case "browser_document_changed":
		reason = "browser_authority_expired"
	}
	if _, ok := agentBrowserDiagnostics[reason]; !ok {
		return "browser_action_failed"
	}
	return reason
}

func normalizeAgentBrowserActionError(err error) error {
	var action *browserruntime.AgentBrowserActionError
	var scopeErr *browserruntime.AgentBrowserScopeError
	switch {
	case errors.As(err, &action) && action.OutcomeUnknown:
		return agentBrowserActionFailure("outcome_unknown", err)
	case errors.As(err, &scopeErr):
		// Expose only a canonical origin. A redirect can contain private
		// paths, query parameters or fragments and is never echoed verbatim.
		safe := *scopeErr
		safe.Origin = "the requested origin"
		if u, e := url.Parse(scopeErr.Origin); e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" {
			safe.Origin = u.Scheme + "://" + u.Host
		}
		return apperror.Wrap(apperror.CodeFailedPrecondition, safe.Error(), err)
	case errors.Is(err, browserruntime.ErrAgentBrowserViewportMismatch):
		return agentBrowserActionFailure("browser_viewport_mismatch", err)
	case errors.Is(err, browserruntime.ErrAgentBrowserStaleReference):
		return agentBrowserActionFailure("stale_browser_reference", err)
	case errors.Is(err, browserruntime.ErrAgentBrowserTargetChanged):
		return agentBrowserActionFailure("browser_target_changed", err)
	case errors.Is(err, browserruntime.ErrAgentBrowserScreenshotUnavailable):
		return agentBrowserActionFailure("browser_screenshot_unavailable", err)
	case errors.Is(err, browserruntime.ErrAgentBrowserNavigationFailed):
		return agentBrowserActionFailure("browser_navigation_failed", err)
	case errors.Is(err, browserruntime.ErrAgentBrowserWaitingUser):
		return agentBrowserActionFailure("browser_waiting_user", err)
	case errors.Is(err, browserruntime.ErrAgentBrowserClosed):
		return agentBrowserActionFailure("browser_session_closed", err)
	case errors.Is(err, errAgentBrowserViewportUnsupported):
		return agentBrowserActionFailure("browser_viewport_unsupported", err)
	case errors.Is(err, errAgentBrowserPreviewOriginChanged):
		return agentBrowserActionFailure("browser_preview_origin_changed", err)
	default:
		return agentBrowserActionFailure("browser_action_failed", err)
	}
}

// AgentBrowserMaxUploadBytes bounds one upload capture; it matches the
// download quarantine budget so neither direction can move more bytes than the
// browser session budget allows.
const AgentBrowserMaxUploadBytes = 16 << 20

// resolveAgentBrowserUpload verifies the requested upload is a real, regular,
// size-bounded file inside the exact workspace root, following symlinks to
// their destination and rejecting any resolution that escapes the root. The
// returned absolute path is what the browser process itself will read. This is
// a check-then-act boundary: a concurrent workspace writer can still swap or
// grow the file between verification and the browser opening it, which is an
// accepted residual within the approved external_write effect. Same-volume
// hardlinks are not detected either: their resolved path always stays inside
// the root, so containing them relies on the same host sandbox assumption that
// already bounds this residual.
func (s *AgentBrowserService) resolveAgentBrowserUpload(ctx context.Context, workspaceID, relative string) (string, error) {
	st, ok := s.store.(fullCDPWorkspaceInfoStore)
	if !ok {
		return "", agentBrowserUnavailable("browser upload workspace unavailable")
	}
	workspace, e := st.GetWorkspaceInfo(ctx, workspaceID)
	if e != nil {
		return "", e
	}
	if workspace.ID != workspaceID || !filepath.IsAbs(workspace.RootPath) {
		return "", agentBrowserUnavailable("browser upload workspace mismatch")
	}
	resolvedRoot, err := filepath.EvalSymlinks(workspace.RootPath)
	if err != nil {
		return "", agentBrowserUnavailable("browser upload workspace is unavailable")
	}
	target := filepath.Join(resolvedRoot, filepath.FromSlash(relative))
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil || resolved == resolvedRoot || !withinResolvedWorkspace(resolvedRoot, resolved) {
		return "", agentBrowserUnavailable("browser upload file is unavailable or escapes the workspace")
	}
	info, err := os.Lstat(resolved)
	if err != nil || !info.Mode().IsRegular() {
		return "", agentBrowserUnavailable("browser upload file is unavailable")
	}
	if info.Size() <= 0 {
		return "", agentBrowserUnavailable("browser upload file is empty")
	}
	if info.Size() > AgentBrowserMaxUploadBytes {
		return "", agentBrowserUnavailable("browser upload file exceeds the size bound")
	}
	return resolved, nil
}

func withinResolvedWorkspace(resolvedRoot, resolved string) bool {
	separator := string(filepath.Separator)
	// A resolved drive root such as C:\ already ends in the separator; appending
	// another one would reject every file on that drive.
	root := resolvedRoot
	if !strings.HasSuffix(root, separator) {
		root += separator
	}
	if runtime.GOOS == "windows" {
		return strings.HasPrefix(strings.ToLower(resolved), strings.ToLower(root))
	}
	return strings.HasPrefix(resolved, root)
}

func (s *AgentBrowserService) persistAgentBrowserScreenshot(ctx context.Context, workspaceID, runID, key string, c browserruntime.AgentBrowserScreenshot) (string, error) {
	actual, e := imageattachment.Validate(c.PNG, c.MediaType, "")
	if e != nil || actual.SHA256 != c.SHA256 || actual.ByteSize != c.Bytes || c.DocumentEpoch == 0 {
		return "", agentBrowserUnavailable("browser screenshot integrity mismatch")
	}
	st, ok := s.store.(fullCDPWorkspaceInfoStore)
	if !ok {
		return "", agentBrowserUnavailable("browser screenshot Workspace unavailable")
	}
	workspace, e := st.GetWorkspaceInfo(ctx, workspaceID)
	if e != nil {
		return "", e
	}
	if workspace.ID != workspaceID || !filepath.IsAbs(workspace.RootPath) {
		return "", agentBrowserUnavailable("browser screenshot Workspace mismatch")
	}
	root, e := os.OpenRoot(workspace.RootPath)
	if e != nil {
		return "", e
	}
	defer root.Close()
	relative := fullCDPScreenshotRelativePath(runID, key)
	if e = root.MkdirAll(filepath.Dir(relative), 0700); e != nil {
		return "", e
	}
	file, e := root.OpenFile(relative, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if errors.Is(e, os.ErrExist) {
		old, x := readBoundedFullCDPArtifact(root, relative, browserruntime.MaxScreenshotBytes)
		if x != nil || !bytesEqual(old, c.PNG) {
			return "", agentBrowserUnavailable("browser artifact already contains different bytes")
		}
	} else if e != nil {
		return "", e
	} else if e = writeFullCDPArtifact(file, c.PNG); e != nil {
		return "", e
	}
	return "workspace:///" + filepath.ToSlash(relative), nil
}
