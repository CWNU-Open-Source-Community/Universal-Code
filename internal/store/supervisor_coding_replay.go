package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/providerhistory"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

var supervisorCodingReplayStatements = []string{
	`CREATE TABLE run_supervisor_coding_replay (
		assistant_message_id INTEGER PRIMARY KEY REFERENCES session_messages(id) ON DELETE CASCADE,
		user_message_id INTEGER NOT NULL REFERENCES session_messages(id) ON DELETE CASCADE,
		run_id TEXT NOT NULL REFERENCES runs(id) ON DELETE CASCADE,
		attempt_id TEXT NOT NULL,
		binding_digest TEXT NOT NULL,
		replay_json TEXT NOT NULL,
		replay_sha256 TEXT NOT NULL
	)`,
}

func insertSupervisorCodingReplayTx(ctx context.Context, tx *sql.Tx, cp domain.SupervisorCheckpoint,
	user, assistant session.Message, replay *llm.CodingTurnReplay,
) error {
	if replay == nil || user.Provenance.SourceKind != session.SourceOperatorMessage ||
		replay.InputSHA256 != session.ContentSHA256(strings.TrimSpace(user.Content)) {
		return nil
	}
	sealed := *replay
	sealed.ReplySHA256 = assistant.Provenance.ContentSHA256
	raw, err := json.Marshal(sealed)
	if err != nil {
		return err
	}
	if len(raw) > llm.MaxCodingTurnReplayBytes {
		return nil
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO run_supervisor_coding_replay
		(assistant_message_id,user_message_id,run_id,attempt_id,binding_digest,replay_json,replay_sha256)
		VALUES (?,?,?,?,?,?,?)`, assistant.ID, user.ID, cp.RunID, cp.AttemptID, replay.BindingDigest, string(raw), providerReplaySHA(raw))
	return err
}

// Only selected, uncompacted messages of the same active Run and route may
// reuse a sealed projection. Missing records (including upgraded chats) leave
// the normal durable transcript available for projection.
func (s *SQLiteStore) LoadSupervisorCodingReplay(ctx context.Context, cp domain.SupervisorCheckpoint,
	binding string, messageIDs []int64,
) (map[int64]providerhistory.CodingTurn, error) {
	if len(messageIDs) == 0 || len(messageIDs) > llm.MaxModelContextSources {
		return nil, nil
	}
	ids, err := json.Marshal(messageIDs)
	if err != nil {
		return nil, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback() }()
	run, _, err := requireActiveSupervisorAttemptTx(ctx, tx, cp)
	if err != nil {
		return nil, err
	}
	rows, err := tx.QueryContext(ctx, `SELECT c.assistant_message_id,c.user_message_id,c.attempt_id,
		c.replay_json,c.replay_sha256 FROM run_supervisor_coding_replay c
		JOIN session_messages a ON a.id=c.assistant_message_id
		JOIN session_messages u ON u.id=c.user_message_id
		WHERE c.run_id=? AND c.binding_digest=? AND a.session_id=? AND u.session_id=a.session_id
		AND a.compacted=0 AND u.compacted=0 AND a.id IN (SELECT value FROM json_each(?))
		ORDER BY a.id DESC`, run.ID, binding, run.SessionID, string(ids))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := make(map[int64]providerhistory.CodingTurn)
	remaining := 4 * llm.MaxCodingTurnReplayBytes
	for rows.Next() {
		var assistantID int64
		var turn providerhistory.CodingTurn
		var raw, digest string
		if err := rows.Scan(&assistantID, &turn.UserMessageID, &turn.AttemptID, &raw, &digest); err != nil {
			return nil, err
		}
		if len(raw) > remaining {
			break
		}
		if len(raw) > llm.MaxCodingTurnReplayBytes || providerReplaySHA([]byte(raw)) != digest ||
			json.Unmarshal([]byte(raw), &turn.Replay) != nil || turn.Replay.BindingDigest != binding {
			continue
		}
		remaining -= len(raw)
		result[assistantID] = turn
	}
	return result, rows.Err()
}
