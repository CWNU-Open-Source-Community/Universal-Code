package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// The result event contains office_file only after OfficeDocumentReceipt has
// verified the completed call for delivery to the chat.
func (s *SQLiteStore) GetThreadDeliveredOfficeFile(ctx context.Context, runID, fileID string) (domain.FileAttachmentInput, error) {
	var data string
	err := s.db.QueryRowContext(ctx, `SELECT json_extract(delivery.payload_json,'$.office_file')
		FROM thread_runs caller
		JOIN thread_runs prior ON prior.thread_id=caller.thread_id AND prior.ordinal<=caller.ordinal
		JOIN sessions origin ON origin.id=prior.session_id
		JOIN run_events delivery ON delivery.run_id=prior.run_id
		WHERE caller.run_id=? AND delivery.type=? AND delivery.source='run_supervisor'
		AND json_extract(delivery.payload_json,'$.tool')='office_document'
		AND json_extract(delivery.payload_json,'$.status')='completed'
		AND json_extract(delivery.payload_json,'$.office_file.workspace_id')=origin.workspace_id
		AND json_extract(delivery.payload_json,'$.office_file.id')=? LIMIT 1`,
		runID, events.SupervisorToolResultEvent, fileID).Scan(&data)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FileAttachmentInput{}, apperror.New(apperror.CodeNotFound, "the document is not an input or Office output of this chat")
	}
	if err != nil {
		return domain.FileAttachmentInput{}, err
	}
	var file domain.WorkspaceFileAttachment
	if err := json.Unmarshal([]byte(data), &file); err != nil {
		return domain.FileAttachmentInput{}, err
	}
	return domain.NewFileAttachmentInput(file), nil
}
