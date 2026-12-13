package application

import (
	"context"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/browserruntime"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

type AgentBrowserServiceReadiness interface {
	CheckAgentBrowserService(context.Context, toolgateway.AgentBrowserCallAuthority, string, string) (runner.CommandServiceReadiness, error)
}

func (s *CommandRuntimeService) CheckAgentBrowserService(ctx context.Context, a toolgateway.AgentBrowserCallAuthority, jobID, url string) (runner.CommandServiceReadiness, error) {
	if s == nil || s.manager == nil || a.Validate() != nil {
		return runner.CommandServiceReadiness{}, runner.ErrCommandRuntimeBoundary
	}
	scoped := len(a.DeclaredOrigins) > 0 &&
		(a.BrowserNetworkAccess == domain.BrowserNetworkRestricted || a.PermissionMode == domain.RunExecutionPermissionAsk || a.PermissionMode == domain.RunExecutionPermissionAuto)
	if !scoped && a.BrowserNetworkAccess == "" {
		// Unscoped service previews keep their Full-activation gate.
		if a.PermissionMode != domain.RunExecutionPermissionFull {
			return runner.CommandServiceReadiness{}, runner.ErrCommandRuntimeBoundary
		}
	} else if scoped {
		// A scoped session may only preview a service inside its declared
		// origins (ADR 0195); membership needs no resolution or live document.
		scope, err := browserruntime.NewAgentBrowserOriginScope(a.DeclaredOrigins)
		if err != nil || !scope.MatchesOrigin(url) {
			return runner.CommandServiceReadiness{}, runner.ErrCommandRuntimeBoundary
		}
	}
	job, err := s.store.GetCommandRuntimeJob(ctx, jobID)
	if err != nil {
		return runner.CommandServiceReadiness{}, err
	}
	check := func(c context.Context) error {
		if job.RunID != a.RunID || job.MissionID != a.MissionID || job.SessionID != a.SessionID || job.WorkspaceID != a.WorkspaceID || job.RootAgentID != a.RootAgentID ||
			job.PermissionSnapshotID != a.PermissionSnapshotID || job.PermissionRevision != a.PermissionRevision || job.RunAuthorizationFence != a.RunAuthorizationFence || job.ModeRevision != a.ModeRevision {
			return runner.ErrCommandRuntimeBoundary
		}
		if a.Role == domain.AgentRoleSpecialist {
			owners, ok := s.store.(interface {
				GetCommandRuntimeJobAttribution(context.Context, string) (domain.AgentAttribution, error)
			})
			if !ok {
				return runner.ErrCommandRuntimeBoundary
			}
			owner, err := owners.GetCommandRuntimeJobAttribution(c, jobID)
			if err != nil || owner.Source != domain.AgentAttributionRecorded || owner.AgentID != a.AgentID {
				return runner.ErrCommandRuntimeBoundary
			}
			current, err := readWorkerExecutionContext(c, s.store, domain.AgentAttemptRef{RunID: a.RunID, AgentID: a.AgentID, AttemptID: a.AgentAttemptID}, s.drydocks)
			if err != nil || workerResourceFingerprint(current.Binding) != a.WorkspaceFingerprint {
				return runner.ErrCommandRuntimeBoundary
			}
			origin, err := readWorkerResourceContext(c, s.store, domain.AgentAttemptRef{RunID: a.RunID, AgentID: owner.AgentID, AttemptID: owner.AgentAttemptID}, s.drydocks)
			if err != nil || workerResourceFingerprint(origin.Binding) != workerResourceFingerprint(current.Binding) {
				return runner.ErrCommandRuntimeBoundary
			}
		}
		current, err := s.commandRuntimeJobBindingsCurrent(c, job)
		if err != nil {
			return err
		}
		if !current {
			return runner.ErrCommandRuntimeBoundary
		}
		return nil
	}
	return s.manager.CheckOwnedCommandService(ctx, runner.CommandRuntimeIdentity(job), url, check)
}

func (m *CommandRuntimeMultiplexer) CheckAgentBrowserService(ctx context.Context, a toolgateway.AgentBrowserCallAuthority, jobID, url string) (runner.CommandServiceReadiness, error) {
	if m != nil {
		for _, service := range m.adapters {
			identity, available, err := service.AdvertisedCommandRuntimeAdapter(ctx, a.RunID, a.PermissionMode)
			if err != nil {
				return runner.CommandServiceReadiness{}, err
			}
			if available && identity.SameBackend(service.adapter) {
				return service.CheckAgentBrowserService(ctx, a, jobID, url)
			}
		}
	}
	return runner.CommandServiceReadiness{JobID: jobID, URL: url, Source: "command_output", State: "unavailable", Reason: "backend_not_available", CheckedAt: time.Now().UTC()}, nil
}
