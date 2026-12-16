package store

// A rejected proposal has no executable tool round, policy grant or Session
// messages. Its immutable diagnostic identifies the specific failed preflight
// that starts a fresh transport group. Old model failures retain their meaning.
var specialistToolFeedbackStatements = []string{
	`CREATE TABLE specialist_tool_feedback (
		agent_attempt_id TEXT NOT NULL REFERENCES specialist_tool_bindings(agent_attempt_id) ON DELETE CASCADE,
		model_attempt INTEGER NOT NULL CHECK(model_attempt>0),
		diagnostic_json TEXT NOT NULL CHECK(json_valid(diagnostic_json)
			AND length(CAST(diagnostic_json AS BLOB)) BETWEEN 2 AND 65536
			AND json_extract(diagnostic_json,'$.version') IS 'tool_request_rejection.v1'
			AND json_type(diagnostic_json,'$.call_count') IS 'integer'
			AND json_extract(diagnostic_json,'$.call_count')>0),
		diagnostic_sha256 TEXT NOT NULL CHECK(length(diagnostic_sha256)=64),
		PRIMARY KEY(agent_attempt_id,model_attempt),
		FOREIGN KEY(agent_attempt_id,model_attempt) REFERENCES specialist_model_calls(agent_attempt_id,model_attempt_number)
	);`,
	`CREATE TRIGGER trg_specialist_tool_feedback_source BEFORE INSERT ON specialist_tool_feedback
	WHEN NOT EXISTS (
		SELECT 1 FROM specialist_model_calls c JOIN run_events e ON e.run_id=c.run_id
		AND e.subject_id=c.agent_attempt_id||':model:'||c.model_attempt_number
		AND e.source='specialist_model_gateway' AND e.type='model.failed'
		WHERE c.agent_attempt_id=NEW.agent_attempt_id AND c.model_attempt_number=NEW.model_attempt
		AND c.protocol_repair=0 AND c.status='failed' AND c.outcome='invalid_response'
		AND c.usage_recorded=1 AND c.retry_planned=0 AND length(c.error_text) BETWEEN 1 AND 1024
		AND json_extract(e.payload_json,'$.tool_feedback')=c.error_text
		AND json_extract(e.payload_json,'$.tool_round')=c.tool_round
		AND json_extract(e.payload_json,'$.tool_call_count')=json_extract(NEW.diagnostic_json,'$.call_count')
		AND NOT EXISTS (SELECT 1 FROM specialist_model_calls later
			WHERE later.agent_attempt_id=c.agent_attempt_id AND later.model_attempt_number>c.model_attempt_number))
	BEGIN SELECT RAISE(ABORT,'Specialist tool feedback requires its rejected model response'); END;`,
	`CREATE TRIGGER trg_specialist_tool_feedback_immutable BEFORE UPDATE ON specialist_tool_feedback
	BEGIN SELECT RAISE(ABORT,'Specialist tool feedback is immutable'); END;`,
	`CREATE TRIGGER trg_specialist_tool_feedback_resolution BEFORE UPDATE OF status ON agent_attempts
	WHEN NEW.status IN ('continued','finished')
	AND EXISTS (SELECT 1 FROM specialist_tool_feedback WHERE agent_attempt_id=OLD.id)
	AND NOT EXISTS (
		SELECT 1 FROM specialist_model_calls c WHERE c.agent_attempt_id=OLD.id
		AND c.model_attempt_number=(SELECT MAX(model_attempt_number) FROM specialist_model_calls WHERE agent_attempt_id=OLD.id)
		AND c.status='completed' AND c.policy_allowed=1 AND c.policy_needs_approval=0
		AND c.action_kind=CASE NEW.status WHEN 'continued' THEN 'continue' ELSE 'finish' END)
	BEGIN SELECT RAISE(ABORT,'Specialist tool feedback requires a subsequent accepted lifecycle action'); END;`,
	`DROP TRIGGER trg_specialist_model_call_phase_sequence;`,
	`CREATE TRIGGER trg_specialist_model_call_phase_sequence BEFORE INSERT ON specialist_model_calls
	WHEN NEW.transport_attempt <> (
		SELECT COUNT(*) + 1 FROM specialist_model_calls
		WHERE agent_attempt_id=NEW.agent_attempt_id AND protocol_repair=NEW.protocol_repair AND tool_round=NEW.tool_round
		AND model_attempt_number>COALESCE((SELECT MAX(model_attempt) FROM specialist_tool_feedback WHERE agent_attempt_id=NEW.agent_attempt_id),0)
		AND model_attempt_number<>COALESCE((SELECT rejected_model FROM specialist_context_projections WHERE agent_attempt_id=NEW.agent_attempt_id),0))
	BEGIN SELECT RAISE(ABORT,'Specialist model call is not the next phase transport attempt'); END;`,
}
