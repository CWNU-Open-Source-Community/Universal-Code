package store

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/idgen"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
)

func claimWakeForExpiryTest(t *testing.T, st *SQLiteStore) (domain.RunWakeLease, domain.RunWakeConsumption) {
	t.Helper()
	ctx := t.Context()
	run := createEligibleRunWakeTestRun(t, ctx, st)
	start := time.Date(2026, 9, 29, 12, 0, 0, 499001, time.UTC)
	intent, op := newRunWakeTestSchedule(run, start, 3)
	if _, _, _, err := st.CreateRunWakeIntent(ctx, intent, op); err != nil {
		t.Fatal(err)
	}
	_, lease, ok, err := st.AcquireRunWake(ctx, intent.ID, "first-owner", idgen.New("lease"), intent.NextWakeAt)
	if err != nil || !ok {
		t.Fatalf("initial lease: acquired=%t err=%v", ok, err)
	}
	key := runmutation.RunWakeConsumptionOperationKey(intent.ID, lease.Generation)
	return lease, domain.RunWakeConsumption{
		ID: idgen.New("consume"), ProtocolVersion: domain.RunWakeConsumptionProtocolVersion,
		IntentID: intent.ID, RunID: run.ID, SessionID: run.SessionID,
		LeaseID: lease.ID, Generation: lease.Generation, OwnerID: lease.OwnerID,
		HandoffOperationKeyDigest: runmutation.RunExecutionHandoffOperationDigest(run.ID, key),
		MaxSteps:                  1, Status: domain.RunWakeConsumptionPrepared,
	}
}

func TestRunWakeUnpreparedOwnerExpiry(t *testing.T) {
	st := openWorkItemTestStore(t)
	for _, operation := range []string{"prepare", "release"} {
		for _, tc := range []struct {
			name   string
			offset time.Duration
			live   bool
		}{{"last_ns", -time.Nanosecond, true}, {"exact", 0, false}, {"next_ns", time.Nanosecond, false}} {
			t.Run(operation+"/"+tc.name, func(t *testing.T) {
				ctx := t.Context()
				lease, request := claimWakeForExpiryTest(t, st)
				at := lease.ExpiresAt.Add(tc.offset)
				before, err := st.ListRunEvents(ctx, request.RunID)
				if err != nil {
					t.Fatal(err)
				}

				// The outgoing writer deliberately runs first. Checking only after
				// takeover would hide the equality bug behind the generation fence.
				if operation == "prepare" {
					request.CreatedAt = at
					_, _, err = st.PrepareRunWakeConsumption(ctx, request)
				} else {
					_, err = st.ReleaseRunWakeForRetry(ctx, lease, at)
				}
				if tc.live && err != nil {
					t.Fatalf("live %s: %v", operation, err)
				}
				if !tc.live && (err == nil || !strings.Contains(err.Error(), "stale")) {
					t.Fatalf("expired %s was not fenced: %v", operation, err)
				}

				_, found, err := st.GetRunWakeConsumption(ctx, lease.IntentID, lease.Generation)
				if err != nil || found != (tc.live && operation == "prepare") {
					t.Fatalf("durable preparation: found=%t err=%v", found, err)
				}
				after, err := st.ListRunEvents(ctx, request.RunID)
				if err != nil || (!tc.live && len(after) != len(before)) {
					t.Fatalf("rejected writer changed audit trail: before=%d after=%d err=%v", len(before), len(after), err)
				}

				next, replacement, acquired, err := st.AcquireRunWake(ctx, lease.IntentID, "replacement", idgen.New("lease"), at)
				if err != nil || acquired == tc.live {
					t.Fatalf("takeover: acquired=%t outgoing_live=%t err=%v", acquired, tc.live, err)
				}
				switch {
				case !tc.live:
					if replacement.Generation != lease.Generation+1 || next.ActiveLeaseID != replacement.ID {
						t.Fatalf("replacement lost generation: intent=%+v lease=%+v", next, replacement)
					}
				case operation == "release":
					if next.Status != domain.RunWakeQueued || !next.NextWakeAt.Equal(at.Add(5*time.Second)) {
						t.Fatalf("live retry lost backoff: %+v", next)
					}
				case next.ActiveLeaseID != lease.ID:
					t.Fatalf("live preparation lost ownership: %+v", next)
				}
			})
		}
	}
}

func TestRunWakeExpiryContendingTransactions(t *testing.T) {
	path := filepath.Join(t.TempDir(), "wake.db")
	first := openCurrentTestDatabase(t, path)
	second, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = second.Close() })
	for _, operation := range []string{"prepare", "release"} {
		t.Run(operation, func(t *testing.T) {
			ctx := t.Context()
			lease, request := claimWakeForExpiryTest(t, first)
			start := make(chan struct{})
			result := make(chan error, 1)
			go func() {
				<-start
				if operation == "prepare" {
					request.CreatedAt = lease.ExpiresAt
					_, _, err := first.PrepareRunWakeConsumption(ctx, request)
					result <- err
				} else {
					_, err := first.ReleaseRunWakeForRetry(ctx, lease, lease.ExpiresAt)
					result <- err
				}
			}()
			close(start)
			next, repl, acquired, err := second.AcquireRunWake(ctx, lease.IntentID, "replacement", idgen.New("lease"), lease.ExpiresAt)
			oldErr := <-result
			if err != nil || !acquired || repl.Generation != lease.Generation+1 || next.ActiveLeaseID != repl.ID ||
				oldErr == nil || !strings.Contains(oldErr.Error(), "stale") {
				t.Fatalf("competing writers: acquired=%t replacement=%+v new_err=%v outgoing_err=%v", acquired, repl, err, oldErr)
			}
		})
	}
}

func TestRunWakePreparedRecoveryAcrossExpiry(t *testing.T) {
	st := openWorkItemTestStore(t)
	for _, offset := range []time.Duration{0, time.Nanosecond} {
		t.Run(offset.String(), func(t *testing.T) {
			ctx := t.Context()
			lease, request := claimWakeForExpiryTest(t, st)
			request.CreatedAt = lease.ExpiresAt.Add(-time.Nanosecond)
			first, replayed, err := st.PrepareRunWakeConsumption(ctx, request)
			if err != nil || replayed {
				t.Fatalf("original preparation: replay=%t err=%v", replayed, err)
			}
			now := lease.ExpiresAt.Add(offset)
			next, _, acquired, err := st.AcquireRunWake(ctx, lease.IntentID, "replacement", idgen.New("lease"), now)
			if err != nil || acquired || next.ActiveLeaseID != lease.ID {
				t.Fatalf("prepared generation reclaimed: acquired=%t err=%v intent=%+v", acquired, err, next)
			}
			request.CreatedAt = now
			got, replayed, err := st.PrepareRunWakeConsumption(ctx, request)
			if err != nil || !replayed || got.ID != first.ID || got.PreparedEventSequence != first.PreparedEventSequence || !got.CreatedAt.Equal(first.CreatedAt) {
				t.Fatalf("durable prepare replay: replay=%t receipt=%+v err=%v", replayed, got, err)
			}
			failed, queued, replayed, err := st.FailRunWakeConsumption(ctx, got.ID, "", "interrupted", "conflict", now)
			if err != nil || replayed || failed.Status != domain.RunWakeConsumptionFailed ||
				queued.Status != domain.RunWakeQueued || queued.ActiveLeaseID != "" {
				t.Fatalf("durable settlement: replay=%t receipt=%+v intent=%+v err=%v", replayed, failed, queued, err)
			}
			var status string
			if err := st.db.QueryRowContext(ctx, "SELECT status FROM run_wake_leases WHERE id = ?", lease.ID).Scan(&status); err != nil || status != string(domain.RunWakeLeaseExpired) {
				t.Fatalf("settled lease: status=%q err=%v", status, err)
			}
		})
	}
}
