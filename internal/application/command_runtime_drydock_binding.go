package application

import (
	"context"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runworktree"
)

// Physical ownership is historical. Runtime authority additionally requires
// the exact current logical Run/Session and the Thread's current holder.
func commandRuntimeDrydockBound(ctx context.Context, store any, workspace runworktree.Workspace,
	runID, missionID, sessionID, sourceID string,
) (bool, error) {
	if workspace.MissionID != missionID || workspace.SourceWorkspaceID != sourceID ||
		(workspace.State != runworktree.StateReady && workspace.State != runworktree.StateDelivered) {
		return false, nil
	}
	if reader, ok := store.(interface {
		RunOwnsCurrentDrydock(context.Context, string, string) (bool, error)
		GetRun(context.Context, string) (domain.Run, error)
	}); ok {
		run, err := reader.GetRun(ctx, runID)
		if err != nil {
			return false, err
		}
		if run.ID != runID || run.MissionID != missionID || run.SessionID != sessionID {
			return false, nil
		}
		return reader.RunOwnsCurrentDrydock(ctx, runID, workspace.ID)
	}
	// Legacy embedders without the continuation contract can only use their
	// original physical owner, never infer a successor from matching paths.
	return workspace.RunID == runID && workspace.SessionID == sessionID, nil
}
