package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestSummarizeBackupsRunningRetryKeepsFailure(t *testing.T) {
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, time.UTC)
	failedAt := now.Add(-time.Hour).Format(time.RFC3339)
	got := summarizeBackups(backup.CoverageSummary{}, []backup.ResourceHealth{{
		LastAttempt:  &backup.HealthBackup{Status: store.BackupStatusRunning, At: now.Format(time.RFC3339)},
		LastFinished: &backup.HealthBackup{Status: store.BackupStatusFailed, At: failedAt},
	}}, now)
	if got.LastFailure != failedAt {
		t.Errorf("LastFailure = %q, want %q", got.LastFailure, failedAt)
	}
}
