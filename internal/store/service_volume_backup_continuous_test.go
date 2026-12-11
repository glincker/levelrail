package store

import (
	"context"
	"testing"
	"time"
)

func TestContinuousCopiesKeepTheirOwnRetention(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)

	if err := db.SetServiceVolumeContinuous(ctx, "web", "data", true); err == nil {
		t.Fatal("turned on without a schedule row")
	}
	set := func(sqlitePath string) {
		t.Helper()
		if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "data", target.ID, "0 3 * * *", 7, 0, sqlitePath); err != nil {
			t.Fatal(err)
		}
	}
	set("app.db")
	if err := db.SetServiceVolumeContinuous(ctx, "web", "data", true); err != nil {
		t.Fatal(err)
	}
	set("app.db")
	if list, err := db.ListContinuousServiceVolumes(ctx); err != nil || len(list) != 1 {
		t.Fatalf("list = %v, %v", list, err)
	}

	for i, key := range []string{"volumes/web/data/a.db", "volumes/web/data/~continuous/b.db", "volumes/web/data/~continuous/c.db"} {
		id, at := "bkh_"+string(rune('a'+i)), time.Date(2026, 1, 1, i, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, ResourceKind: BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", TargetID: target.ID, ObjectKey: key, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, id, BackupStatusSucceeded, 1, "sum", "", at); err != nil {
			t.Fatal(err)
		}
	}
	full, err := db.ListSucceededVolumeBackups(ctx, "web", "data")
	if err != nil || len(full) != 1 {
		t.Fatalf("full = %v, %v", full, err)
	}
	if newest, err := db.ListNewestSucceededBackups(ctx); err != nil || len(newest) != 1 || newest[0].ID != "bkh_a" {
		t.Fatalf("drills must check the scheduled backup: %v, %v", newest, err)
	}
	if rows, err := db.ListServiceVolumeBackupHistory(WithLegacyBackups(ctx), "web", "data", 1, nil); err != nil || len(rows) != 1 || rows[0].ID != "bkh_c" {
		t.Fatalf("plain history = %v, %v", rows, err)
	}
	if rows, err := db.ListServiceVolumeBackupHistory(ScheduledBackupsOnly(WithLegacyBackups(ctx)), "web", "data", 1, nil); err != nil || len(rows) != 1 || rows[0].ID != "bkh_a" {
		t.Fatalf("scheduled history = %v, %v", rows, err)
	}
	second := newTestBackupTarget()
	second.ID, second.Name = "bkt_copy", "second"
	if err := db.SaveBackupTarget(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := db.EnqueueBackupCopies(ctx, second.ID, "2000-01-01T00:00:00Z", "2026-01-02T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if queued, err := db.ClaimBackupCopies(ctx, 10); err != nil || len(queued) != 1 || queued[0].BackupHistoryID != "bkh_a" {
		t.Fatalf("queued = %+v, %v", queued, err)
	}
	if pruned, err := db.PruneServiceVolumeBackupHistory(ctx, "web", "data", 1, time.Time{}); err != nil || len(pruned) != 0 {
		t.Fatalf("schedule retention touched continuous copies: %v, %v", pruned, err)
	}
	if pruned, err := db.PruneContinuousVolumeBackups(ctx, "web", "data", 1); err != nil || len(pruned) != 1 {
		t.Fatalf("pruned = %v, %v", pruned, err)
	}

	set("")
	got, err := db.GetServiceVolumeBackupSchedule(ctx, "web", "data")
	if err != nil || got.Continuous {
		t.Fatalf("dropping sqlite_path must turn copies off: %+v, %v", got, err)
	}
}
