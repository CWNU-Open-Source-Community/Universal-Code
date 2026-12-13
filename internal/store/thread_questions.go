package store

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

type questionRound struct {
	domain.ThreadQuestionRequest
	attempt string
	round   int
}

func (s *SQLiteStore) ListPendingThreadQuestions(ctx context.Context, threadID string) ([]domain.ThreadQuestionRequest, error) {
	rounds, err := readThreadQuestionRounds(ctx, s.db, threadID, "")
	if err != nil {
		return nil, err
	}
	requests := make([]domain.ThreadQuestionRequest, len(rounds))
	for i := range rounds {
		requests[i] = rounds[i].ThreadQuestionRequest
	}
	return requests, nil
}

func (s *SQLiteStore) GetThreadQuestionRequest(ctx context.Context, threadID, requestID string) (domain.ThreadQuestionRequest, error) {
	group, err := getThreadQuestionRound(ctx, s.db, threadID, requestID)
	return group.ThreadQuestionRequest, err
}

func getThreadQuestionRound(ctx context.Context, db sqliteQueryer, threadID, requestID string) (questionRound, error) {
	if !domain.ValidAgentID(requestID) {
		return questionRound{}, apperror.New(apperror.CodeInvalidArgument, "a question request id is required")
	}
	rounds, err := readThreadQuestionRounds(ctx, db, threadID, requestID)
	if err != nil {
		return questionRound{}, err
	}
	if len(rounds) != 1 || rounds[0].RequestID != requestID {
		return questionRound{}, apperror.New(apperror.CodeNotFound, "question request was not found in this chat")
	}
	return rounds[0], nil
}

// Only successful questions in a settled native batch can be answered. The
// first successful call identifies the whole form, including parallel calls.
func readThreadQuestionRounds(ctx context.Context, db sqliteQueryer, threadID, requestID string) ([]questionRound, error) {
	query := `SELECT call.run_id, call.turn, call.attempt_id, call.round, call.call_id, call.payload_json, COALESCE(reply.answers_json,'')
		FROM thread_runs binding
		JOIN run_supervisor_tool_calls call ON call.run_id=binding.run_id
		JOIN run_supervisor_tool_rounds batch ON batch.run_id=call.run_id AND batch.turn=call.turn AND batch.attempt_id=call.attempt_id AND batch.round=call.round
		LEFT JOIN thread_question_replies reply ON reply.run_id=call.run_id AND reply.turn=call.turn AND reply.attempt_id=call.attempt_id AND reply.round=call.round
		WHERE binding.thread_id=? AND call.tool_name='ask_user' AND call.status='completed' AND batch.completed_at IS NOT NULL`
	args := []any{threadID}
	if requestID == "" {
		query += " AND reply.message_id IS NULL"
	} else {
		query += ` AND EXISTS (SELECT 1 FROM run_supervisor_tool_calls origin WHERE origin.run_id=call.run_id AND origin.turn=call.turn
			AND origin.attempt_id=call.attempt_id AND origin.round=call.round AND origin.call_id=?)`
		args = append(args, requestID)
	}
	rows, err := db.QueryContext(ctx, query+" ORDER BY binding.ordinal, call.turn, call.attempt_id, call.round, call.position", args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var groups []questionRound
	for rows.Next() {
		var runID, attempt, callID, payload, answers string
		var turn, round int
		if err := rows.Scan(&runID, &turn, &attempt, &round, &callID, &payload, &answers); err != nil {
			return nil, err
		}
		n := len(groups)
		if n == 0 || groups[n-1].RunID != runID || groups[n-1].Turn != turn || groups[n-1].attempt != attempt || groups[n-1].round != round {
			group := questionRound{ThreadQuestionRequest: domain.ThreadQuestionRequest{
				ThreadID: threadID, RunID: runID, Turn: turn, RequestID: callID,
			}, attempt: attempt, round: round}
			if answers != "" {
				if err := json.Unmarshal([]byte(answers), &group.Answers); err != nil {
					return nil, err
				}
			}
			groups = append(groups, group)
		}
		var question domain.ThreadQuestion
		if err := json.Unmarshal([]byte(payload), &question); err != nil {
			return nil, err
		}
		group := &groups[len(groups)-1]
		group.Questions = append(group.Questions, question)
	}
	return groups, rows.Err()
}

func bindThreadQuestionReplyTx(ctx context.Context, tx *sql.Tx, request domain.ThreadMessageIntentRequest, messageID string) error {
	reply := request.QuestionReply
	group, err := getThreadQuestionRound(ctx, tx, request.ThreadID, reply.RequestID)
	if err != nil {
		return err
	}
	content, err := group.ReplyContent(*reply)
	if err != nil || content != request.Content || group.ReplyOperationKey() != request.OperationKey {
		return apperror.New(apperror.CodeInvalidArgument, "answer does not match its original questions")
	}
	if group.Answers != nil {
		return apperror.New(apperror.CodeConflict, "these questions have already been answered")
	}
	answers, err := json.Marshal(reply.Answers)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `INSERT INTO thread_question_replies (run_id,turn,attempt_id,round,message_id,answers_json)
		VALUES (?,?,?,?,?,?)`, group.RunID, group.Turn, group.attempt, group.round, messageID, string(answers))
	return err
}
