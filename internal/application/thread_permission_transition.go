package application

import (
	"context"
	"sync"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

// HTTP creates a service per request. Serialize the short permission mutations
// through the process-local authority update as well as the durable commit.
// Otherwise a concurrent downgrade can revoke a grant between the upgrade's
// final read and activation, then have the stale grant reinstalled.
var executionPermissionMutation sync.Mutex

type pendingThreadPermissionStore interface {
	PendingThreadExecutionPermission(context.Context, string) (domain.ThreadExecutionPermissionSnapshot, bool, error)
	ApplyPendingThreadExecutionPermission(context.Context, string, string, domain.RunExecutionLease) (
		domain.RunExecutionPermissionSnapshot, bool, error)
}

// Call before preparing a new operation, never while executing or replaying
// an existing proposal. An empty lease permits an idle boundary only.
func applyPendingThreadPermission(ctx context.Context, store any,
	authority *domain.ExecutionPermissionRuntimeAuthority, runID string, lease domain.RunExecutionLease,
) error {
	state, ok := store.(pendingThreadPermissionStore)
	if !ok {
		return nil
	}
	preference, found, err := state.PendingThreadExecutionPermission(ctx, runID)
	if err != nil || !found {
		return apperror.Normalize(err)
	}
	executionPermissionMutation.Lock()
	defer executionPermissionMutation.Unlock()
	full := preference.Mode == domain.RunExecutionPermissionFull
	if full && !authority.AllowsThreadFullAccess(preference, nil) {
		// Historical preferences are not grants. A fresh process must wait
		// for an explicit operator confirmation.
		return nil
	}
	snapshot, applied, err := state.ApplyPendingThreadExecutionPermission(ctx, runID, preference.ID, lease)
	if err != nil || !applied {
		return apperror.Normalize(err)
	}
	authority.RevokeRun(runID)
	if !full {
		return nil
	}
	// Bind only an existing live grant. This path must never activate Full
	// based solely on data from the permission ledger.
	grant, bound, err := authority.BindThreadRun(preference.ThreadID, snapshot)
	if err != nil || !bound || grant.ThreadPermissionSnapshotID != preference.ID ||
		grant.ThreadPermissionRevision != preference.Revision {
		authority.RevokeRun(runID)
		return apperror.Wrap(apperror.CodeFailedPrecondition,
			"Full Access confirmation is no longer active for this conversation", err)
	}
	return nil
}
