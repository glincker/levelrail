package store

import (
	"context"
	"testing"
)

func TestSetBackupCopySettings_RepointsUnfinishedCopies(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	primary := seedBackupTarget(t, db)
	h := BackupHistory{ID: "bkh_a", DatabaseName: "db", TargetID: primary.ID, ObjectKey: "a", StartedAt: "2026-01-01T00:00:00Z"}
	if err := db.StartBackupHistory(ctx, h); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, h.ID, BackupStatusSucceeded, 1, "", "", h.StartedAt); err != nil {
		t.Fatal(err)
	}
	if err := db.SetBackupCopySettings(ctx, true, "bkt_broken", "2025-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueBackupCopies(ctx, "bkt_broken", "2025-01-01T00:00:00Z", "2026-01-02T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if err := db.SetBackupCopySettings(ctx, true, "bkt_new", "2026-01-03T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	got, err := db.ClaimBackupCopies(ctx, 5)
	if err != nil || len(got) != 1 || got[0].TargetID != "bkt_new" || got[0].Attempts != 1 {
		t.Fatalf("claim = %+v, %v, want the copy on the new destination", got, err)
	}
}

func TestClaimBackupCopies_FailingCopyDoesNotBlockNewer(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	primary := seedBackupTarget(t, db)
	for i, id := range []string{"bkh_broken", "bkh_fresh"} {
		at := []string{"2026-01-01T00:00:00Z", "2026-02-01T00:00:00Z"}[i]
		h := BackupHistory{ID: id, DatabaseName: "db", TargetID: primary.ID, ObjectKey: id, StartedAt: at}
		if err := db.StartBackupHistory(ctx, h); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "", "", at); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.EnqueueBackupCopies(ctx, "bkt_second", "2025-01-01T00:00:00Z", "2026-02-02T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	first, err := db.ClaimBackupCopies(ctx, 1)
	if err != nil || len(first) != 1 || first[0].BackupHistoryID != "bkh_broken" {
		t.Fatalf("first claim = %+v, %v", first, err)
	}
	if err := db.FinishBackupCopy(ctx, "bkh_broken", 0, "object missing", "2026-02-02T00:01:00Z"); err != nil {
		t.Fatal(err)
	}
	next, err := db.ClaimBackupCopies(ctx, 1)
	if err != nil || len(next) != 1 || next[0].BackupHistoryID != "bkh_fresh" {
		t.Fatalf("next claim = %+v, %v, want the untried copy", next, err)
	}
}
