package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestBackupLoopWakesForManualOnlyRepositories(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "lr.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if work, err := hasScheduledBackups(db)(ctx); err != nil || work {
		t.Fatalf("empty database: work %v err %v", work, err)
	}
	const at = "2026-01-01T00:00:00Z"
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "t1", Name: "nas", Provider: store.BackupProviderCustom, Endpoint: store.ShareEndpointScheme + "s1", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: "h1", DatabaseName: "d", TargetID: "t1", ObjectKey: "restic:web/data/abcdef01", StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishBackupHistory(ctx, "h1", store.BackupStatusSucceeded, 1, "", "", at); err != nil {
		t.Fatal(err)
	}
	if work, err := hasScheduledBackups(db)(ctx); err != nil || !work {
		t.Fatalf("manual snapshot only: work %v err %v", work, err)
	}
}
