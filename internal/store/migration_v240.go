package store

import "strings"

func conversationToolMigrationStatements() []string {
	// Rebuild only the calls ledger. v239 widened positions to 16 and also
	// migrated the rounds/replay tables, which do not change here.
	update := strings.NewReplacer(
		"run_supervisor_tool_calls_v232", "run_supervisor_tool_calls_v240",
		"run_supervisor_tool_calls_v231", "run_supervisor_tool_calls_v239",
		"CHECK(position BETWEEN 1 AND 4)", "CHECK(position BETWEEN 1 AND 16)",
		"'work_item_create',", "'work_item_create', 'work_item_list', 'work_item_transition', 'subagent_control', 'ask_user', 'session_goal', 'schedule_task',",
		"'workspace_view_image',", "'workspace_view_image', 'present', 'office_document', 'run_code',",
	)
	statements := workspaceImageSupervisorLedgerStatements()
	for index, statement := range statements {
		statements[index] = update.Replace(statement)
	}
	statements = append(statements, workItemTransitionOperationsSchema)
	statements = append(statements, threadQuestionSchema...)
	statements = append(statements, modelScheduleOperationSchema)
	return append(statements, sessionGoalSchema...)
}
