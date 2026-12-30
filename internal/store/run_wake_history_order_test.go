package store_test

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runmutation"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"path/filepath"
	"testing"
	"time"
)

func TestLatestRunWakeFollowsDurableScheduleOrder(t *testing.T) {
	for _, tc := range []struct {
		name          string
		first, second time.Duration
	}{
		{"whole_to_fraction", 0, time.Millisecond}, {"fraction_prefix", 100 * time.Millisecond, 101 * time.Millisecond},
		{"same_instant", 100 * time.Millisecond, 100 * time.Millisecond}, {"wall_clock_steps_back", 500 * time.Millisecond, 400 * time.Millisecond},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := t.Context()
			path := filepath.Join(t.TempDir(), "history.db")
			st, err := store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = st.Close() }()
			run := createScheduledStoreRun(t, st)
			if _, err = st.EnqueueOperatorSteering(ctx, domain.EnqueueOperatorSteeringRequest{RunID: run.ID, SessionID: run.SessionID, Content: "history test", OperationKey: "steer-for-history", RequestedBy: "operator"}); err != nil {
				t.Fatal(err)
			}
			anchor := time.Now().UTC().Add(-5 * time.Second).Truncate(time.Second)
			schedule := func(id string, when time.Time) domain.RunWakeOperation {
				t.Helper()
				intent := domain.RunWakeIntent{ID: id, ProtocolVersion: domain.RunWakeIntentProtocolVersion, RunID: run.ID, SessionID: run.SessionID, Status: domain.RunWakeQueued, MaxAttempts: 2, InitialDelaySeconds: 1, BaseBackoffSeconds: 5, MaxBackoffSeconds: 20, MaxElapsedSeconds: 120, NextWakeAt: when.Add(time.Second), DeadlineAt: when.Add(120 * time.Second), CreatedAt: when, UpdatedAt: when}
				op := domain.RunWakeOperation{ProtocolVersion: domain.RunWakeControlProtocolVersion, KeyDigest: runmutation.RunWakeOperationDigest(run.ID, "schedule-"+id), RequestFingerprint: runmutation.RunWakeScheduleRequestFingerprint(run.ID, "operator", 2, 1, 5, 20, 120), Action: domain.RunWakeSchedule, IntentID: id, RunID: run.ID, RequestedBy: "operator", CreatedAt: when}
				_, op, replayed, err := st.CreateRunWakeIntent(ctx, intent, op)
				if err != nil || replayed {
					t.Fatalf("create: replay=%v err=%v", replayed, err)
				}
				return op
			}
			if got, found, err := application.NewRunWakeControlService(st).Get(ctx, run.ID); err != nil || found {
				t.Fatalf("empty history: %v %v %v", got, found, err)
			}
			older := schedule("wake-z-older", anchor.Add(tc.first))
			control := application.NewRunWakeControlService(st)
			cancel := func(key string) (application.RunWakeControlResult, error) {
				return control.Cancel(ctx, application.CancelRunWakeRequest{Version: domain.RunWakeControlProtocolVersion, RunID: run.ID, OperationKey: key, RequestedBy: "operator"})
			}
			if _, err := cancel("cancel-older-wake"); err != nil {
				t.Fatal(err)
			}
			newer := schedule("wake-a-newer", anchor.Add(tc.second))
			if newer.EventSequence <= older.EventSequence {
				t.Fatal("fixture did not produce two distinct schedule receipts")
			}
			if err = st.Close(); err != nil {
				t.Fatal(err)
			}
			st, err = store.Open(path)
			if err != nil {
				t.Fatal(err)
			}
			control = application.NewRunWakeControlService(st)
			got, found, getErr := control.Get(ctx, run.ID)
			if getErr != nil || !found || got.ID != newer.IntentID || got.Status != domain.RunWakeQueued {
				t.Errorf("Get selected %s/%s; want queued %s; err=%v", got.ID, got.Status, newer.IntentID, getErr)
			}
			result, cancelErr := cancel("cancel-newer-wake")
			if cancelErr != nil || result.Intent.ID != newer.IntentID || result.Intent.Status != domain.RunWakeCancelled {
				t.Fatalf("cannot cancel current wake: result=%s/%s err=%v", result.Intent.ID, result.Intent.Status, cancelErr)
			}
			got, found, err = control.Get(ctx, run.ID)
			if err != nil || !found || got.ID != newer.IntentID || got.Status != domain.RunWakeCancelled {
				t.Fatalf("terminal history selected %s/%s err=%v", got.ID, got.Status, err)
			}
		})
	}
}
