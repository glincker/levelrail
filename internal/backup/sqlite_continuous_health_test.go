package backup

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestProtectionHealthIgnoresContinuousCopies(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "db.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	target := newTestTarget()
	if err := db.SaveBackupTarget(ctx, target); err != nil {
		t.Fatal(err)
	}
	rows := []struct{ id, key, at string }{
		{"bkh_full", "volumes/web/data/a.db", "2026-01-01T00:00:00Z"},
		{"bkh_copy", "volumes/web/data" + store.ContinuousCopyMarker + "b.db", "2026-01-02T00:00:00Z"},
	}
	for _, r := range rows {
		if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: r.id, ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data", TargetID: target.ID, ObjectKey: r.key, StartedAt: r.at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishBackupHistory(ctx, r.id, store.BackupStatusSucceeded, 1, "sum", "", r.at); err != nil {
			t.Fatal(err)
		}
	}
	health, err := (&Protection{Store: db}).Health(ctx)
	if err != nil || len(health) != 1 {
		t.Fatalf("health = %+v, %v", health, err)
	}
	h := health[0]
	if h.BackupCount != 2 || h.LastBackup == nil || h.LastBackup.ID != "bkh_full" || h.LastAttempt == nil || h.LastAttempt.ID != "bkh_full" {
		t.Fatalf("health row = %+v", h)
	}
}
