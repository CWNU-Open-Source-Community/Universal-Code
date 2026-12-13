package store

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"unicode/utf8"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/session"
)

// Session rows can include an input whose turn is still open, imported
// evidence, and intermediate tool output. Only completed root-turn receipts
// bind an exact pair of conversational messages to the parent Thread.
func completedParentTurnSources(ctx context.Context, tx *sql.Tx, scope historyScope) ([]workerHistoryParentSource, error) {
	rows, err := tx.QueryContext(ctx, `SELECT u.id,a.id FROM thread_runs b
	 JOIN run_events e ON e.run_id=b.run_id AND e.source='run_supervisor' AND e.type=?
	 JOIN session_messages u ON u.id=json_extract(e.payload_json,'$.user_message_id') AND u.session_id=b.session_id AND u.role='user'
	 JOIN session_messages a ON a.id=json_extract(e.payload_json,'$.assistant_message_id') AND a.session_id=b.session_id AND a.role='assistant'
	 WHERE b.thread_id=? AND COALESCE(json_extract(e.payload_json,'$.tool_round_boundary'),0)=0
	 ORDER BY b.ordinal,e.sequence LIMIT ?`, events.AgentTurnCompletedEvent, scope.threadID, maxWorkerHistorySnapshotSources/2+1)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	ids := []int64{}
	for rows.Next() {
		var user, assistant int64
		if err := rows.Scan(&user, &assistant); err != nil {
			return nil, err
		}
		ids = append(ids, user, assistant)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(ids) > maxWorkerHistorySnapshotSources {
		return nil, apperror.New(apperror.CodeResourceExhausted, "fork exceeds the parent history snapshot limit")
	}
	sources := make([]workerHistoryParentSource, 0, len(ids))
	for _, id := range ids {
		record, parts, err := readHistoryMessage(ctx, tx, scope, id)
		if err != nil {
			return nil, err
		}
		sources = append(sources, workerHistoryParentSource{Record: record, Parts: map[string]string{"content": session.ContentSHA256(parts["content"])}})
	}
	return sources, nil
}

// Project whole turns, newest first within the same bounded history budget
// used by the worker. Keep the complete, immutable source set available to
// delegated history tools when older turns do not fit the model window.
func (s *SQLiteStore) WorkerForkHistory(ctx context.Context, ref domain.AgentAttemptRef, maxBytes int) ([]domain.WorkerForkTurn, error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	_, child, _, err := loadActiveAgentAttemptTx(ctx, tx, ref)
	if err != nil {
		return nil, err
	}
	if child.Worker.EffectiveHistoryScope() != domain.WorkerHistoryForkCompleted || maxBytes < 2 || maxBytes > 64*1024 {
		return nil, apperror.New(apperror.CodeFailedPrecondition, "worker has no approved fork or the history budget is invalid")
	}
	sources, err := loadWorkerParentHistoryTx(ctx, tx, child)
	if err != nil {
		return nil, err
	}
	if len(sources)%2 != 0 {
		return nil, errors.New("forked parent history has an incomplete turn")
	}
	scope, err := s.historyScope(ctx, tx, child.RunID)
	if err != nil {
		return nil, err
	}
	turns := []domain.WorkerForkTurn{}
	for i := len(sources) - 2; i >= 0; i -= 2 {
		user, inputs, err := readWorkerParentHistoryInScope(ctx, tx, scope, sources[i])
		if err != nil {
			return nil, err
		}
		assistant, replies, err := readWorkerParentHistoryInScope(ctx, tx, scope, sources[i+1])
		if err != nil {
			return nil, err
		}
		if user.Role != "user" || assistant.Role != "assistant" || user.SessionID != assistant.SessionID {
			return nil, errors.New("forked parent turn records no longer match")
		}
		turn := domain.WorkerForkTurn{User: inputs["content"], Assistant: replies["content"]}
		size := len(turn.User) + len(turn.Assistant)
		if size > maxBytes {
			if len(turns) > 0 {
				break
			}
			turn.User = cutForkText(turn.User, maxBytes/2)
			turn.Assistant = cutForkText(turn.Assistant, maxBytes-len(turn.User))
			turn.Excerpt = true
			turns = append(turns, turn)
			break
		}
		turns = append(turns, turn)
		maxBytes -= size
	}
	slices.Reverse(turns)
	return turns, nil
}

func cutForkText(text string, limit int) string {
	if len(text) <= limit {
		return text
	}
	for limit > 0 && !utf8.RuneStart(text[limit]) {
		limit--
	}
	return text[:limit]
}
