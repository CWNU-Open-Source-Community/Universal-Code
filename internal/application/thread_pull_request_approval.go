package application

import (
	"context"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/approval"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/gitmutation"
)

type threadPullRequestApprovalStore interface {
	GetRemoteOperation(context.Context, string) (gitmutation.RemoteRecord, bool, error)
	GetThreadByRun(context.Context, string) (domain.Thread, error)
	CheckThreadGitIdle(context.Context, string, string, *domain.RunExecutionLease) error
	DecideApproval(context.Context, approval.DecisionRequest) (approval.DecisionResult, error)
}

func recheckThreadPullRequestApproval(ctx context.Context, base ApprovalControlStore, a approval.Record) error {
	st, ok := base.(threadPullRequestApprovalStore)
	if !ok {
		return apperror.New(apperror.CodeFailedPrecondition, "task pull request approval source is unavailable")
	}
	row, found, err := st.GetRemoteOperation(ctx, a.ProposalID)
	if err != nil {
		return err
	}
	p, authorityFingerprint, decodeErr := decodeThreadPRIntent(row.SpecJSON)
	if !found || decodeErr != nil || p.Version != ThreadPullRequestVersion || !p.DraftOnly || p.OperationID != row.ID || p.RunID != row.RunID || p.WorkspaceID != row.WorkspaceID || p.Draft.Validate() != nil || row.Operation != gitmutation.RemoteCreatePR || row.StartedAt != nil || row.CompletedAt != nil || p.ApprovalFingerprint != row.RequestFingerprint || threadPRFingerprint(p, authorityFingerprint) != row.RequestFingerprint || !threadPRApprovalMatches(p, a) {
		return apperror.New(apperror.CodeFailedPrecondition, "draft approval source changed or is no longer pending")
	}
	t, err := st.GetThreadByRun(ctx, p.RunID)
	if err != nil {
		return err
	}
	if t.ID != p.ThreadID || t.WorkspaceID != p.SourceWorkspaceID {
		return apperror.New(apperror.CodeConflict, "draft approval belongs to another task")
	}
	// No provider or model work occurs here. Creation subsequently rechecks the
	// live connection, permission, lease, exact local commit and remote branches.
	return st.CheckThreadGitIdle(ctx, p.ThreadID, p.RunID, nil)
}
