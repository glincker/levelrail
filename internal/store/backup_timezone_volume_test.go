package store

import (
	"context"
	"testing"
)

func TestVolumeAndComposeBackupTimezone(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "uploads", "", "0 2 * * *", 7, 0, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceVolumeBackupTimezone(ctx, "web", "uploads", "Europe/Berlin"); err != nil {
		t.Fatal(err)
	}
	// Other writers of the schedule must not reset the zone.
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "uploads", "", "0 3 * * *", 7, 0, ""); err != nil {
		t.Fatal(err)
	}
	vol, err := db.GetServiceVolumeBackupSchedule(ctx, "web", "uploads")
	if err != nil || vol.BackupTimezone != "Europe/Berlin" {
		t.Fatalf("zone = %q err = %v", vol.BackupTimezone, err)
	}
	if err := db.SetServiceVolumeBackupSchedule(ctx, "web", "uploads", "", "", 0, 0, ""); err != nil {
		t.Fatal(err)
	}
	if vol, err = db.GetServiceVolumeBackupSchedule(ctx, "web", "uploads"); err != nil || vol.BackupTimezone != "" {
		t.Fatalf("cleared zone = %q err = %v", vol.BackupTimezone, err)
	}

	cfg := ComposeServiceBackup{App: "shop", Service: "db", Engine: "postgres", BackupSchedule: "0 2 * * *", BackupTimezone: "Asia/Tokyo", Enabled: true}
	if err := db.UpsertComposeServiceBackup(ctx, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetComposeServiceBackup(ctx, "shop", "db")
	if err != nil || got.BackupTimezone != "Asia/Tokyo" {
		t.Fatalf("compose zone = %q err = %v", got.BackupTimezone, err)
	}
}
