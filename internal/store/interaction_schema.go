package store

var threadQuestionSchema = []string{
	`CREATE TABLE thread_question_replies (
		run_id TEXT NOT NULL, turn INTEGER NOT NULL, attempt_id TEXT NOT NULL, round INTEGER NOT NULL,
		message_id TEXT NOT NULL UNIQUE REFERENCES operator_steering_messages(id),
		answers_json TEXT NOT NULL CHECK(json_valid(answers_json) AND json_type(answers_json)='object'),
		PRIMARY KEY(run_id, turn, attempt_id, round),
		FOREIGN KEY(run_id,turn,attempt_id,round) REFERENCES run_supervisor_tool_rounds(run_id,turn,attempt_id,round)
	);`,
}
