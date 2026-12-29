package store

// Frozen with migration 246. Keep timestamps byte-for-byte unchanged: the
// expressions are comparison/index keys, not a new persistence format.
var runWakeExactDueIndexes = []string{
	`CREATE INDEX idx_run_wake_intents_exact_due ON run_wake_intents(
		substr(replace(rtrim(next_wake_at, 'Z'), '.', '') || '000000000', 1, 28),
		substr(replace(rtrim(created_at, 'Z'), '.', '') || '000000000', 1, 28), id
	) WHERE status IN ('queued', 'leased');`,
}
