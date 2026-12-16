package store

import "strings"

// A live policy change has two safe entry points. The operator may change an
// idle chat. During a turn only its current execution owner can consume the
// exact pending selection, between tool rounds. Never mutate the original
// operation or transfer a pending approval to the new snapshot.
func threadPermissionBoundaryStatements(previous []migration) []string {
	const execution = "trg_run_execution_permission_snapshot_insert"
	const browser = "trg_run_browser_cdp_permission_snapshot_insert"
	extend := func(name, anchor, extra string) string {
		var definition string
		for _, step := range previous {
			for _, statement := range step.Statements {
				if strings.HasPrefix(statement, "CREATE TRIGGER "+name+"\n") {
					definition = statement
				}
			}
		}
		if strings.Count(definition, anchor) != 1 {
			panic("missing current Run permission boundary in " + name)
		}
		return strings.Replace(definition, anchor, extra+" OR\n\t\t\t\t\t\t\t\t"+anchor, 1)
	}
	return []string{
		`CREATE VIEW thread_permission_boundaries AS
		SELECT r.id AS run_id, coalesce(l.lease_id,'') AS lease_id,
			coalesce(l.generation,0) AS lease_generation
		FROM runs r
		LEFT JOIN run_execution_leases l ON l.run_id=r.id AND l.status='active'
			AND julianday(l.expires_at)>julianday('now')
		LEFT JOIN run_supervisor_checkpoints c ON c.run_id=r.id AND c.phase='turn_started'
		WHERE r.status='running'
			AND (c.run_id IS NULL OR (l.lease_id=c.lease_id AND l.generation=c.lease_generation))
			AND NOT EXISTS (SELECT 1 FROM agent_nodes a WHERE a.run_id=r.id
				AND (a.status='running' OR a.active_attempt_id<>'')
				AND (a.role<>'root' OR c.run_id IS NULL OR a.active_attempt_id IS NOT c.attempt_id))
			AND NOT EXISTS (SELECT 1 FROM operator_steering_deliveries d WHERE d.run_id=r.id
				AND d.status='prepared' AND (c.run_id IS NULL OR d.attempt_id IS NOT c.attempt_id))
			AND NOT EXISTS (SELECT 1 FROM run_supervisor_tool_rounds tr WHERE tr.run_id=r.id
				AND tr.attempt_id=c.attempt_id AND tr.completed_at IS NULL)
			AND NOT EXISTS (SELECT 1 FROM tool_approvals a WHERE a.run_id=r.id AND a.status='pending')
			AND NOT EXISTS (SELECT 1 FROM command_runtime_jobs j WHERE j.run_id=r.id
				AND j.state IN ('prepared','running','stopping'))
			AND NOT EXISTS (SELECT 1 FROM terminal_sessions t WHERE t.run_id=r.id AND t.state IN ('starting','running'))
			AND NOT EXISTS (SELECT 1 FROM host_command_proposal_execution_intents i WHERE i.run_id=r.id
				AND NOT EXISTS (SELECT 1 FROM host_command_proposal_results result WHERE result.request_id=i.request_id))
			AND NOT EXISTS (SELECT 1 FROM file_edit_apply_operations o WHERE o.run_id=r.id
				AND NOT EXISTS (SELECT 1 FROM file_edit_apply_results result WHERE result.operation_key_digest=o.operation_key_digest));`,
		// Both operation ledgers are immutable. The deferred FKs allow the
		// evidence for a running transition to be checked BEFORE its insert.
		`CREATE TABLE thread_permission_applications (
			thread_snapshot_id TEXT PRIMARY KEY REFERENCES thread_execution_permission_operations(snapshot_id) DEFERRABLE INITIALLY DEFERRED,
			run_snapshot_id TEXT NOT NULL UNIQUE REFERENCES run_execution_permission_operations(snapshot_id) DEFERRABLE INITIALLY DEFERRED,
			previous_cdp_id TEXT NOT NULL REFERENCES run_browser_cdp_permission_snapshots(id),
			lease_id TEXT NOT NULL, lease_generation INTEGER NOT NULL,
			CHECK ((lease_id='' AND lease_generation=0) OR (lease_id<>'' AND lease_generation>0))
		) WITHOUT ROWID;`,
		`CREATE TRIGGER trg_thread_permission_application_insert BEFORE INSERT ON thread_permission_applications
		WHEN EXISTS (SELECT 1 FROM run_execution_permission_snapshots WHERE id=NEW.run_snapshot_id)
		BEGIN SELECT RAISE(ABORT,'Cannot rebind a prior Run permission'); END;`,
		`CREATE TRIGGER trg_thread_permission_application_update BEFORE UPDATE ON thread_permission_applications
		BEGIN SELECT RAISE(ABORT,'Thread permission application is immutable'); END;`,
		`CREATE TRIGGER trg_thread_permission_application_delete BEFORE DELETE ON thread_permission_applications
		BEGIN SELECT RAISE(ABORT,'Thread permission application is immutable'); END;`,
		"DROP TRIGGER " + execution + ";",
		extend(execution, "((run.status IN ('created', 'paused') OR (", `EXISTS (
									SELECT 1 FROM thread_permission_applications a
									JOIN thread_execution_permission_snapshots p ON p.id=a.thread_snapshot_id
									JOIN threads t ON t.id=p.thread_id AND t.active_run_id=run.id AND t.status='active'
									JOIN thread_permission_boundaries b ON b.run_id=run.id
										AND b.lease_id=a.lease_id AND b.lease_generation=a.lease_generation
									LEFT JOIN thread_execution_permission_operations op ON op.snapshot_id=p.id
									WHERE a.run_snapshot_id=NEW.id AND p.mission_id=run.mission_id
										AND p.protocol_version='thread_execution_permission.v2' AND p.revision>1
										AND p.mode=NEW.mode AND p.operator_confirmed=NEW.operator_confirmed
										AND p.requested_by=NEW.requested_by AND p.policy_version=NEW.policy_version
										AND julianday(p.created_at)<=julianday(NEW.created_at)
										AND p.revision=(SELECT max(revision) FROM thread_execution_permission_snapshots WHERE thread_id=p.thread_id)
										AND ((op.snapshot_id IS NULL AND a.lease_id='' AND p.created_at=NEW.created_at)
											OR (op.current_run_effect='deferred' AND op.current_run_id=run.id
												AND op.current_run_permission_snapshot_id=previous.id))
								)`),
		"DROP TRIGGER " + browser + ";",
		extend(browser, "(NEW.mode = 'full_debug'\n\t\t\t\t\t\t\t\t\t\tAND previous.mode = 'restricted'", `(run.status='running' AND NEW.mode='full_debug' AND previous.mode='restricted'
										AND EXISTS (
											SELECT 1 FROM thread_permission_applications a
											JOIN run_execution_permission_snapshots p ON p.id=a.run_snapshot_id
											JOIN run_execution_permission_snapshots old ON old.run_id=p.run_id AND old.revision=p.revision-1
											WHERE a.previous_cdp_id=previous.id AND p.run_id=run.id
												AND p.mode='full' AND p.operator_confirmed=1 AND p.requested_by=NEW.requested_by
												AND old.mode NOT IN ('full','debug','full_access')
												AND p.revision=(SELECT max(revision) FROM run_execution_permission_snapshots WHERE run_id=run.id)
										))`),
	}
}
