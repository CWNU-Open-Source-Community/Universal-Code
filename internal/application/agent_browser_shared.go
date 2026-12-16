package application

import (
	"context"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func (s *AgentBrowserService) startRuntime(ctx context.Context, a toolgateway.AgentBrowserCallAuthority, slot *agentBrowserSlot) (agentBrowserRuntime, error) {
	runtimeAuthority := browserruntime.AgentBrowserAuthority{RunID: a.RunID, ManagerBootID: a.ManagerBootID, SessionID: a.BrowserSessionID, Generation: a.SessionGeneration, PermissionSnapshotID: a.PermissionSnapshotID, PermissionRevision: a.PermissionRevision, PermissionActivation: slot.activation, RunAuthorizationFence: a.RunAuthorizationFence, PermissionMode: string(a.PermissionMode)}
	request := browserruntime.AgentBrowserStartRequest{HomePath: s.options.HomePath, Authority: runtimeAuthority, Product: s.options.Product, Headless: s.options.Headless, RuntimeDeadline: time.Now().Add(s.options.SessionLifetime), NetworkMode: browserruntime.AgentBrowserNetworkMode(a.BrowserNetworkAccess), ScopedOrigins: append([]string(nil), a.DeclaredOrigins...), ReviewNetworkWrite: s.reviewNetworkWrite(a), CheckAuthority: func(c context.Context, received browserruntime.AgentBrowserAuthority) error {
		if received != runtimeAuthority {
			return agentBrowserUnavailable("runtime activation does not match its private slot")
		}
		return s.checkResource(c, a)
	}}
	if s.options.SharedPage != nil && a.Role == domain.AgentRoleRoot {
		page, err := s.options.SharedPage(ctx, request)
		if err != nil {
			return nil, err
		}
		attached, err := browserruntime.AttachAgentBrowser(ctx, request, page)
		if err != nil {
			// Attach already released the lease or reported pending cleanup.
			// Converting its nil pointer to agentBrowserRuntime would leave a
			// non-nil interface and make the caller cancel a nonexistent handle.
			return nil, err
		}
		return attached, nil
	}
	return s.launch(ctx, request)
}

func (slot *agentBrowserSlot) failStartLocked(err error) error {
	slot.closed = true
	slot.view.State = "failed"
	slot.view.UpdatedAt = time.Now().UTC()
	failure := normalizeAgentBrowserActionError(err)
	slot.view.FailureReason = failure.Error()
	var launchFailure *browserruntime.AgentBrowserLaunchError
	if errors.As(err, &launchFailure) && launchFailure.Cleanup.SessionID == slot.authority.BrowserSessionID {
		receipt := launchFailure.Cleanup
		receipt.CleanupPending = !receipt.Complete()
		slot.view.Cleanup = &receipt
	}
	return failure
}

// AttachSharedPage is an operator-only composition entry point. It grants no
// durable tool call and dispatches no navigation, input, snapshot or screenshot.
// All model operations still require their exact started call and live lease.
func (s *AgentBrowserService) AttachSharedPage(ctx context.Context, runID string) (AgentBrowserView, error) {
	if s == nil || s.options.SharedPage == nil {
		return AgentBrowserView{}, agentBrowserUnavailable("shared browser host is unavailable")
	}
	a, err := s.authorityForAdvertisement(ctx, runID)
	if err != nil {
		return AgentBrowserView{}, err
	}
	s.mu.Lock()
	slot := s.slots[agentBrowserSlotKey(a)]
	s.mu.Unlock()
	if slot == nil {
		return AgentBrowserView{}, agentBrowserUnavailable("browser session is unavailable")
	}
	if err := slot.lockAction(ctx); err != nil {
		return AgentBrowserView{}, err
	}
	defer slot.unlockAction()
	if err = s.check(ctx, a); err != nil {
		return AgentBrowserView{}, err
	}
	s.mu.Lock()
	if slot.runtime != nil {
		s.mu.Unlock()
		return s.GetStatus(ctx, runID)
	}
	slot.launchAttempted = true
	slot.view.State = "starting"
	s.mu.Unlock()
	runtime, err := s.startRuntime(ctx, a, slot)
	if err != nil {
		s.mu.Lock()
		failure := slot.failStartLocked(err)
		view := s.projectSlotLocked(slot)
		s.mu.Unlock()
		return view, failure
	}
	s.mu.Lock()
	retired := s.closed || slot.closed || s.slots[agentBrowserSlotKey(a)] != slot
	slot.runtime = runtime
	s.mu.Unlock()
	go s.observeRuntimeDone(slot, runtime)
	if retired {
		runtime.Cancel()
		return AgentBrowserView{}, agentBrowserUnavailable("shared page retired during attachment")
	}
	if err = s.check(ctx, a); err != nil {
		runtime.Cancel()
		return AgentBrowserView{}, err
	}
	return s.GetStatus(ctx, runID)
}

// DetachForUser revokes the agent slot before waiting for an in-flight action.
// The native adapter releases only agent control; its page and login survive.
func (s *AgentBrowserService) DetachForUser(ctx context.Context, runID, sessionID string) (AgentBrowserView, error) {
	if s == nil || s.options.SharedPage == nil {
		return AgentBrowserView{}, agentBrowserUnavailable("shared browser host is unavailable")
	}
	return s.Close(ctx, runID, sessionID)
}
