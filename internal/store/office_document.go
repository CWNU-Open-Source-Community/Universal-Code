package store

import "context"

func (s *SQLiteStore) OfficeFileProducedByRun(ctx context.Context, runID, fileID string) (bool, error) {
	var found bool
	err := s.db.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM run_supervisor_tool_calls
		WHERE run_id=? AND tool_name='office_document' AND status='completed'
		AND json_extract(json_extract(result_json,'$.stdout'),'$.file.id')=?)`, runID, fileID).Scan(&found)
	return found, err
}
