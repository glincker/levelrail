package store

import (
	"context"
	"testing"
)

func TestBackupTombstoneKeepsItsDestination(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	for _, id := range []string{"t1", "copies"} {
		if err := db.SaveBackupTarget(ctx, BackupTarget{ID: id, Name: id, Provider: BackupProviderAWS, Bucket: "first", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	key := "pg/pg-20260101T000000Z-h1.dump"
	if err := db.StartBackupHistory(ctx, BackupHistory{ID: "h1", DatabaseName: "pg", TargetID: "t1", ObjectKey: key, StartedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if referenced, err := db.BackupKeyReferenced(ctx, key); err != nil || !referenced {
		t.Fatalf("referenced = %v, %v, want true while the record exists", referenced, err)
	}
	if err := db.DeleteBackupHistory(ctx, "h1"); err != nil {
		t.Fatal(err)
	}
	if referenced, err := db.BackupKeyReferenced(ctx, key); err != nil || referenced {
		t.Fatalf("referenced = %v, %v, want false after the delete", referenced, err)
	}
	// The target changed while the delete was failing: the record names the storage the delete was sent to.
	if err := db.UpdateBackupTarget(ctx, "t1", "t1", BackupProviderAWS, "", "", "second"); err != nil {
		t.Fatal(err)
	}
	if err := db.AddBackupTombstone(ctx, "t1", key, BackupDestinationID("", "", "first"), "denied"); err != nil {
		t.Fatal(err)
	}
	stone, found, err := db.GetBackupTombstone(ctx, "t1", key)
	if err != nil || !found {
		t.Fatalf("tombstone found = %v, %v", found, err)
	}
	if err := db.BumpBackupTombstone(ctx, stone.ID, "still denied"); err != nil {
		t.Fatal(err)
	}
	stone, _, err = db.GetBackupTombstone(ctx, "t1", key)
	if err != nil || stone.Destination != BackupDestinationID("", "", "first") || stone.Reason != "still denied" || stone.Attempts != 1 {
		t.Fatalf("after a retry = %+v, %v, want the first bucket's destination", stone, err)
	}

	// A row written before destinations were recorded.
	if _, err := db.ExecContext(ctx, `INSERT INTO backup_object_tombstones (target_id, object_key, reason, created_at) VALUES ('t1', 'old', 'denied', '')`); err != nil {
		t.Fatal(err)
	}
	old, found, err := db.GetBackupTombstone(ctx, "t1", "old")
	if err != nil || !found || old.Destination != "" || old.Reason != "denied" {
		t.Fatalf("old row = %+v, %v, %v, want no destination", old, found, err)
	}
	if other, err := db.ListBackupTombstonesForTarget(ctx, "copies"); err != nil || len(other) != 0 {
		t.Fatalf("second target tombstones = %+v, %v, want none", other, err)
	}
}
