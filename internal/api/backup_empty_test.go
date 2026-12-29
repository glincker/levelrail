package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/store"
)

func TestEmptyNewestBackupIsNoRestoreProof(t *testing.T) {
	now := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
	passed := now.Add(-time.Hour).Format(time.RFC3339)
	h := &backup.ResourceHealth{
		LastBackup:          &backup.HealthBackup{ID: "bkh_1", At: passed, Status: store.BackupStatusSucceeded, Empty: true},
		LastVerifiedRestore: &backup.DrillSummary{At: passed, Status: store.DrillStatusPassed},
	}

	res := resourceProofState(h, now, 24*time.Hour)
	if res.State != proofNever || !res.LatestBackupEmpty {
		t.Fatalf("proof = %+v, want never proven and marked empty", res)
	}
	if got := lossItemFrom(res, "web", true, false).Status; got != lossNoBackup {
		t.Errorf("loss status = %s, want %s", got, lossNoBackup)
	}
}
