package backup

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type skipRecordingStore struct {
	*fakeScheduleStore
	reasons []string
}

func (s *skipRecordingStore) SetDatabaseBackupSkip(_ context.Context, _, reason string, _ time.Time) error {
	s.reasons = append(s.reasons, reason)
	s.dbs[0].BackupSkipReason = reason
	return nil
}

func TestScheduler_Tick_SkipsStoppedDatabaseAndResumes(t *testing.T) {
	fs := &skipRecordingStore{fakeScheduleStore: &fakeScheduleStore{dbs: []store.DesiredDatabase{scheduledDB("main", "0 3 * * *", 0)}}}
	fs.dbs[0].Suspended = true
	runner := &fakeScheduledRunner{}
	s := NewScheduler(fs, runner, nil, nil)
	tick := func(day, hour int) {
		t.Helper()
		s.Now = func() time.Time { return time.Date(2026, 8, day, hour, 0, 0, 0, time.UTC) }
		if err := s.Tick(context.Background()); err != nil {
			t.Fatalf("Tick() error = %v", err)
		}
	}

	tick(15, 1)
	tick(15, 3)
	if len(runner.calls) != 0 || len(fs.reasons) != 1 || fs.reasons[0] != SkipReasonDatabaseStopped {
		t.Fatalf("calls = %d, reasons = %v, want no run and one recorded skip", len(runner.calls), fs.reasons)
	}

	fs.dbs[0].Suspended = false
	tick(16, 3)
	if len(runner.calls) != 1 || fs.dbs[0].BackupSkipReason != "" {
		t.Fatalf("calls = %d, skip = %q, want one run and the skip cleared", len(runner.calls), fs.dbs[0].BackupSkipReason)
	}
}
