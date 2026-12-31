package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestRecentBackupsByDatabaseBatchMatchesFallback(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	if err := db.SaveBackupTarget(ctx, store.BackupTarget{ID: "tgt_1", Name: "s3", Provider: "aws", Bucket: "backups"}); err != nil {
		t.Fatal(err)
	}
	for id, at := range map[string]string{"old": "2026-03-01T00:00:00Z", "mid": "2026-03-02T00:00:00Z", "new": "2026-03-03T00:00:00Z"} {
		if err := db.StartBackupHistory(ctx, store.BackupHistory{ID: id, DatabaseName: "main", TargetID: "tgt_1", ObjectKey: id, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(name string) {
		t.Helper()
		got, err := rt.recentBackupsByDatabase(ctx, []string{"main", "none"}, 2)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if h := got["main"]; len(h) != 2 || h[0].ID != "new" || h[1].ID != "mid" || len(got["none"]) != 0 {
			t.Errorf("%s: got %+v", name, got)
		}
		if empty, err := rt.recentBackupsByDatabase(ctx, nil, 2); err != nil || len(empty) != 0 {
			t.Errorf("%s: no names gave %v, %v", name, empty, err)
		}
	}
	check("batched")
	// Embedding the interface hides the batch method.
	rt.backupHistory = struct{ BackupHistoryStore }{rt.backupHistory}
	check("per database")
}
