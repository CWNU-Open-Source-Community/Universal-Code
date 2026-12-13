package store

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
)

// The parent can park its own turn while an owned job or an explicitly awaited
// child needs the Run to remain active. Pending operator reviews take priority.
func supervisorRetainedWorkTx(ctx context.Context, tx *sql.Tx, run domain.Run, rootID, attemptID string, now time.Time) (bool, string, error) {
	available, err := storeTableExists(ctx, tx, "command_runtime_jobs")
	if err != nil || !available {
		return false, "", err
	}
	var retain bool
	var childID string
	err = tx.QueryRowContext(ctx, `SELECT
		EXISTS (SELECT 1 FROM command_runtime_jobs job
		 WHERE job.run_id=? AND job.session_id=? AND job.mission_id=? AND job.root_agent_id=?
		 AND job.state='running' AND job.started_at IS NOT NULL AND job.completed_at IS NULL
		 AND job.tree_reaped=0 AND julianday(job.owner_expires_at)>julianday(?)),
		COALESCE((SELECT n.id FROM run_supervisor_tool_calls c JOIN agent_nodes n
		 ON n.id=json_extract(c.result_json,'$.metadata.awaiting_agent_id') AND n.run_id=c.run_id
		 WHERE c.run_id=? AND c.attempt_id=? AND n.parent_id=? AND n.role='specialist'
		 AND c.tool_name='subagent_control' AND c.status='completed' AND json_extract(c.payload_json,'$.action')='wait'
		 AND n.id=json_extract(c.payload_json,'$.agent_id') ORDER BY c.round,c.position LIMIT 1),'')
		WHERE NOT EXISTS (SELECT 1 FROM tool_approvals approval
		 WHERE approval.run_id=? AND approval.session_id=? AND approval.status='pending')
		AND NOT EXISTS (SELECT 1 FROM host_command_proposals proposal
		 WHERE proposal.run_id=? AND proposal.session_id=? AND NOT EXISTS
		 (SELECT 1 FROM host_command_proposal_reviews review WHERE review.proposal_id=proposal.id))`,
		run.ID, run.SessionID, run.MissionID, rootID, ts(now),
		run.ID, attemptID, rootID, run.ID, run.SessionID, run.ID, run.SessionID).Scan(&retain, &childID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, "", nil
	}
	return retain, childID, err
}

// A completed wait applies to the checkpoint immediately following that turn.
// A later operator turn replaces it even if it uses the same Run.
func (s *SQLiteStore) AwaitedSubagent(ctx context.Context, runID string) (string, error) {
	var childID string
	err := s.db.QueryRowContext(ctx, `SELECT COALESCE((SELECT json_extract(e.payload_json,'$.awaiting_agent_id')
	 FROM run_supervisor_checkpoints cp JOIN runs r ON r.id=cp.run_id JOIN run_events e ON e.run_id=cp.run_id
	 WHERE cp.run_id=? AND r.status='running' AND cp.phase=? AND e.type=? AND e.source='run_supervisor'
	 AND json_extract(e.payload_json,'$.turn')=cp.next_turn-1 ORDER BY e.sequence DESC LIMIT 1), '')`,
		runID, domain.SupervisorWaiting, events.AgentTurnCompletedEvent).Scan(&childID)
	return childID, err
}
