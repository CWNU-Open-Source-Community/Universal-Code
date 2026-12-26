package store

// Frozen in migration 245. The predicate is shared with the indexed lookup:
// the ledger accepts historical payloads not checked by a JSON constraint.
// Index malformed starts without parsing them; projection still reports the
// original error when one would actually be read.
const transcriptModelStartPredicate = `type='model.started' AND source='model_gateway'
	AND CASE WHEN json_valid(payload_json) THEN COALESCE(json_extract(payload_json,'$.purpose'),'')='' ELSE 1 END`

var transcriptAndScheduledIndexes = []string{
	`CREATE INDEX idx_run_events_primary_model_start
	ON run_events(run_id, sequence) WHERE ` + transcriptModelStartPredicate + `;`,
	`CREATE INDEX idx_scheduled_jobs_exact_wake ON scheduled_jobs(status,
		substr(replace(rtrim(next_wake_at, 'Z'), '.', '') || '000000000', 1, 28), id) WHERE status='active';`,
	`CREATE INDEX idx_scheduled_jobs_exact_expiry ON scheduled_jobs(status,
		substr(replace(rtrim(active_lease_expires_at, 'Z'), '.', '') || '000000000', 1, 28), id)
		WHERE status='active' AND active_lease_generation>0;`,
}
