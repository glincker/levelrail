package store

import (
	"testing"
	"time"
)

func TestBucketBackupDaysUsesLocalDate(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*60*60)
	now := time.Date(2026, 1, 3, 1, 0, 0, 0, time.UTC)
	runs := []BackupRunPoint{
		{StartedAt: "2026-01-01T23:30:00Z", Status: BackupStatusFailed},
	}

	utc := BucketBackupDays(runs, now, time.UTC, 3)
	if utc[0].Date != "2026-01-01" || utc[0].Failed != 1 || utc[1].Failed != 0 {
		t.Errorf("utc buckets = %+v", utc)
	}
	local := BucketBackupDays(runs, now, tokyo, 3)
	if local[1].Date != "2026-01-02" || local[1].Failed != 1 || local[0].Failed != 0 {
		t.Errorf("tokyo buckets = %+v", local)
	}
	// A day with only failed runs differs from a day with none.
	if local[1] == local[2] {
		t.Errorf("failed day and empty day look the same: %+v", local)
	}
}
