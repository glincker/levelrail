package backup

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduler_Tick_VerifyFailedSkipsPrune(t *testing.T) {
	fakeStore := &fakeScheduleStore{
		dbs: []store.DesiredDatabase{scheduledDB("main", "0 3 * * *", 1)},
		volumes: []store.ServiceVolumeBackupConfig{
			{ServiceName: "web", VolumeName: "data", BackupTargetID: "bkt_1", BackupSchedule: "0 3 * * *", BackupRetain: 1},
		},
	}
	verifier := &fakeVerifier{err: errors.New("checksum mismatch")}
	s := NewScheduler(fakeStore, &fakeScheduledRunner{}, nil, nil)
	s.Verifier = verifier
	tick := func(day, hour int) {
		t.Helper()
		s.Now = func() time.Time { return time.Date(2026, 8, day, hour, 0, 0, 0, time.UTC) }
		if err := s.Tick(context.Background()); err != nil {
			t.Fatalf("Tick() error = %v", err)
		}
	}

	tick(15, 1)
	tick(15, 3)
	if len(verifier.calls) != 2 {
		t.Fatalf("verify calls = %d, want 2", len(verifier.calls))
	}
	if len(fakeStore.pruned) != 0 || len(fakeStore.volumePrunedCalls) != 0 {
		t.Fatalf("pruned after failed verification: db %d, volume %d, want 0", len(fakeStore.pruned), len(fakeStore.volumePrunedCalls))
	}

	verifier.err = nil
	tick(16, 3)
	if len(fakeStore.pruned) != 1 || len(fakeStore.volumePrunedCalls) != 1 {
		t.Fatalf("pruned after verified run: db %d, volume %d, want 1 each", len(fakeStore.pruned), len(fakeStore.volumePrunedCalls))
	}
}
