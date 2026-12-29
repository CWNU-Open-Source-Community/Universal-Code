package scheduler

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"testing"
	"time"
)

func TestPeriodicBackoffSlotSpacing(t *testing.T) {
	anchor := time.Date(2026, 9, 29, 12, 0, 0, 123456789, time.UTC)
	for _, tc := range []struct {
		name                   string
		interval, finish, want time.Duration
		unchanged              int
	}{
		{"exact_endpoint", 60 * time.Second, time.Minute, 2 * time.Minute, 1},
		{"missed_many_slots", time.Minute, 20*time.Minute + time.Second, 22 * time.Minute, 2},
		{"nonmultiple_backoff_cap", 7 * time.Minute, time.Second, 14 * time.Minute, 3},
		{"configured_interval_above_cap", 24 * time.Hour, 3 * time.Second, 24 * time.Hour, 10},
	} {
		t.Run(tc.name, func(t *testing.T) {
			schedule := domain.ScheduledJobSchedule{Kind: domain.ScheduledJobPeriodic, Timezone: "UTC", AnchorAt: anchor, IntervalSeconds: int64(tc.interval / time.Second), MisfirePolicy: domain.ScheduledJobMisfireRunOnce}
			next, err := NextOccurrence(schedule, anchor.Add(tc.finish))
			got := BackoffObservation(next, tc.interval, tc.unchanged)
			if err != nil || !got.Equal(anchor.Add(tc.want)) {
				t.Fatalf("next=%v err=%v want=%v", got, err, anchor.Add(tc.want))
			}
		})
	}
}
