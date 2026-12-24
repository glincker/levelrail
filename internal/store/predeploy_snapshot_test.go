package store

import (
	"context"
	"errors"
	"testing"
)

func TestPredeploySnapshotSettingsAndRows(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	s, err := db.GetPredeploySnapshotSettings(ctx, "web")
	if err != nil || s.Mode != PredeployModeOff {
		t.Fatalf("default settings = %+v, %v; want off", s, err)
	}
	if err := db.SetPredeploySnapshotSettings(ctx, "web", PredeploySnapshotSettings{Mode: PredeployModeRequire, TargetID: "bkt_1"}); err != nil {
		t.Fatalf("set settings: %v", err)
	}
	if s, _ = db.GetPredeploySnapshotSettings(ctx, "web"); s.Mode != PredeployModeRequire || s.TargetID != "bkt_1" {
		t.Fatalf("settings = %+v", s)
	}

	for i, id := range []string{"pds_a", "pds_b"} {
		err := db.SavePredeploySnapshot(ctx, PredeploySnapshot{
			ID: id, App: "web", PriorDeployID: "dep_0", DatabaseName: "main", Status: PredeploySnapshotSucceeded,
			BackupHistoryID: "bkh_" + id, CreatedAt: "2026-10-28T00:00:0" + string(rune('1'+i)) + "Z",
		})
		if err != nil {
			t.Fatalf("save %s: %v", id, err)
		}
	}
	if err := db.AttachPredeploySnapshotsToDeploy(ctx, []string{"pds_b"}, "dep_1"); err != nil {
		t.Fatalf("attach: %v", err)
	}
	forDeploy, err := db.ListPredeploySnapshotsForDeploy(ctx, "web", "dep_1")
	if err != nil || len(forDeploy) != 1 || forDeploy[0].ID != "pds_b" {
		t.Fatalf("for deploy = %+v, %v", forDeploy, err)
	}
	all, err := db.ListPredeploySnapshots(ctx, "web")
	if err != nil || len(all) != 2 || all[0].ID != "pds_b" {
		t.Fatalf("list = %+v, %v; want newest first", all, err)
	}
	if err := db.SetPredeploySnapshotRestore(ctx, "pds_b", "main-rb-1", PredeployRestoreSucceeded, ""); err != nil {
		t.Fatalf("set restore: %v", err)
	}
	if err := db.SetPredeploySnapshotRestore(ctx, "missing", "x", PredeployRestoreFailed, "e"); !errors.Is(err, ErrPredeploySnapshotNotFound) {
		t.Fatalf("missing restore err = %v", err)
	}
	if err := db.DeletePredeploySnapshot(ctx, "pds_a"); err != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestDeletedAppReleasesPredeployTarget(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	seed := func() {
		t.Helper()
		if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "web:1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetPredeploySnapshotSettings(ctx, "web", PredeploySnapshotSettings{Mode: PredeployModeRequire, TargetID: target.ID}); err != nil {
			t.Fatal(err)
		}
	}
	mode := func() string {
		t.Helper()
		s, err := db.GetPredeploySnapshotSettings(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		return s.Mode
	}
	seed()
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got := mode(); got != PredeployModeOff {
		t.Fatalf("mode after delete = %q, want off", got)
	}

	// An undoable delete keeps the setting for a restore, but it must not pin the target.
	seed()
	if err := db.AddRecentlyDeleted(ctx, RecentlyDeleted{Kind: RecentlyDeletedApp, Name: "web", Snapshot: "{}"}); err != nil {
		t.Fatal(err)
	}
	var inUse *BackupTargetInUseError
	if _, err := db.RetireBackupTarget(ctx, target.ID); !errors.As(err, &inUse) {
		t.Fatalf("retire with a live app = %v, want in use", err)
	}
	if err := db.DeleteDesiredService(WithKeptRevisions(ctx), "web"); err != nil {
		t.Fatal(err)
	}
	if got := mode(); got != PredeployModeRequire {
		t.Fatalf("mode in undo window = %q, want require", got)
	}
	if _, err := db.RetireBackupTarget(ctx, target.ID); err != nil {
		t.Fatalf("retire after delete: %v", err)
	}
	if err := db.PurgeDeletedAppData(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got := mode(); got != PredeployModeOff {
		t.Fatalf("mode after purge = %q, want off", got)
	}
}

func TestKeptAppGroupKeepsServiceSettings(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveApp(ctx, App{ID: "shop", Name: "shop", CreatedAt: "now", UpdatedAt: "now"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, DesiredService{Name: "shop-web", Image: "web:1", Port: 80, AppID: "shop"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetPredeploySnapshotSettings(ctx, "shop-web", PredeploySnapshotSettings{Mode: PredeployModeRequire}); err != nil {
		t.Fatal(err)
	}
	if gone, err := db.DeleteAppIfOrphaned(ctx, "shop"); err != nil || gone {
		t.Fatalf("DeleteAppIfOrphaned = %v, %v; want kept", gone, err)
	}
	if s, err := db.GetPredeploySnapshotSettings(ctx, "shop-web"); err != nil || s.Mode != PredeployModeRequire {
		t.Fatalf("settings = %+v, %v; want require", s, err)
	}
	if err := db.DeleteApp(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	if s, err := db.GetPredeploySnapshotSettings(ctx, "shop-web"); err != nil || s.Mode != PredeployModeOff {
		t.Fatalf("settings = %+v, %v; want off", s, err)
	}
}
