package application

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/fileedit"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

// threadActivityFileEditPreviewStore is deliberately optional so legacy and
// diagnostic stores can still project old activity rows. Production SQLite
// implements it and therefore advertises a diff only after the durable edit is
// found and rebound to the exact Run Session and original workspace ownership.
type threadActivityFileEditPreviewStore interface {
	GetFileEditPreview(context.Context, string) (fileedit.Preview, error)
}

type threadActivityFileEditOwnershipStore interface {
	FileEditWorkspaceBelongsToRun(context.Context, string, string, string) (bool, error)
}

func (s *ThreadActivityDetailService) enrichThreadActivityFileEdit(ctx context.Context,
	run domain.Run, detail *ThreadActivityFileEditDetail,
) error {
	if detail == nil || detail.EditID == "" {
		return nil
	}
	previews, ok := s.store.(threadActivityFileEditPreviewStore)
	if !ok {
		return nil
	}
	preview, err := previews.GetFileEditPreview(ctx, detail.EditID)
	if err != nil {
		normalized := apperror.Normalize(err)
		if apperror.CodeOf(normalized) == apperror.CodeNotFound {
			return nil
		}
		return normalized
	}
	mission, err := s.store.GetMission(ctx, run.MissionID)
	if err != nil {
		return apperror.Normalize(err)
	}
	belongs := preview.WorkspaceID == mission.WorkspaceID
	if ownership, ok := s.store.(threadActivityFileEditOwnershipStore); ok {
		belongs, err = ownership.FileEditWorkspaceBelongsToRun(ctx, run.ID, preview.SessionID, preview.WorkspaceID)
		if err != nil {
			return apperror.Normalize(err)
		}
	}
	if preview.ID != detail.EditID || preview.SessionID != run.SessionID || !belongs {
		return apperror.New(apperror.CodeFailedPrecondition,
			"durable Thread file-edit diff has an inconsistent Run binding")
	}
	if preview.Diff == "" {
		return nil
	}
	if !utf8.ValidString(preview.Diff) || len([]byte(preview.Diff)) > fileedit.MaxDiffBytes ||
		redact.String(preview.Diff) != preview.Diff {
		return apperror.New(apperror.CodeFailedPrecondition,
			"durable Thread file-edit diff is not a safe bounded projection")
	}

	detail.DiffAvailable = true
	if action := safeThreadActivityFactIdentity(preview.Operation); action != "" {
		detail.Action = action
	}
	if path := safeThreadActivityPath(preview.Path); path != "" {
		detail.Path = path
	}
	detail.DestinationPath = safeThreadActivityPath(preview.DestinationPath)
	if status := safeThreadActivityFactIdentity(preview.Status); status != "" {
		detail.ApplyStatus = status
	}
	detail.Applied = detail.Applied || preview.Status == fileedit.StatusApplied
	detail.Diff = safeThreadActivityDiffSummary(preview.Diff, detail.Action,
		detail.Path, detail.DestinationPath)
	if strings.TrimSpace(detail.Diff.Summary) == "" {
		detail.Diff.Summary = threadActivityEditSummary(detail.Action, detail.Path,
			detail.DestinationPath, detail.ApplyStatus)
	}
	return nil
}
