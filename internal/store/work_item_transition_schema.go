package store

// Each successful model transition records its exact resulting version in the
// same transaction as the work item. A later transition may change it again.
const workItemTransitionOperationsSchema = `CREATE TABLE work_item_transition_operations (
	operation_key_digest TEXT PRIMARY KEY,
	request_fingerprint TEXT NOT NULL,
	invocation_id TEXT NOT NULL UNIQUE REFERENCES run_tool_calls(id) ON DELETE CASCADE,
	work_item_id TEXT NOT NULL REFERENCES work_items(id) ON DELETE CASCADE,
	status TEXT NOT NULL CHECK(status IN ('pending','in_progress','blocked','completed','cancelled')),
	version INTEGER NOT NULL CHECK(version > 0)
)`
