package store

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestMarkRunCanceledReadsAsCanceled(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	target := seedBackupTarget(t, db)
	at := time.Date(2026, 8, 14, 0, 0, 0, 0, time.UTC)
	for _, id := range []string{"stopped", "failed", "finished"} {
		if err := db.StartBackupHistory(ctx, BackupHistory{ID: id, DatabaseName: "main", TargetID: target.ID, ObjectKey: "k/" + id, StartedAt: at.Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
		at = at.Add(time.Minute)
	}
	mark := func(kind RunKind, id string) {
		t.Helper()
		if err := db.MarkRunCanceled(ctx, kind, id, at); err != nil {
			t.Fatal(err)
		}
	}
	finish := func(id, status string) {
		t.Helper()
		if err := db.FinishBackupHistory(ctx, id, status, 0, "", "", at.Format(time.RFC3339)); err != nil {
			t.Fatal(err)
		}
	}
	mark(RunKindBackup, "stopped")
	if h, err := db.GetBackupHistory(ctx, "stopped"); err != nil || h.Status != BackupStatusRunning {
		t.Fatalf("a marked run still cleaning up = %q, %v", h.Status, err)
	}
	finish("stopped", BackupStatusFailed)
	finish("failed", BackupStatusFailed)
	mark(RunKindBackup, "finished")
	finish("finished", BackupStatusSucceeded)
	rows, err := db.ListBackupHistory(ctx, "main", 10, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.ID] = r.Status
	}
	if got["stopped"] != BackupStatusCanceled || got["failed"] != BackupStatusFailed || got["finished"] != BackupStatusSucceeded {
		t.Errorf("statuses = %v", got)
	}

	if err := db.StartRestoreHistory(ctx, RestoreHistory{ID: "rsh_1", DatabaseName: "main", BackupHistoryID: "finished", StartedAt: at.Format(time.RFC3339)}); err != nil {
		t.Fatal(err)
	}
	mark(RunKindRestore, "rsh_1")
	if err := db.FinishRestoreHistory(ctx, "rsh_1", BackupStatusFailed, "canceled", at.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	if h, err := db.GetRestoreHistory(ctx, "rsh_1"); err != nil || h.Status != BackupStatusCanceled || h.DatabaseName != "main" {
		t.Errorf("restore = %+v, %v", h, err)
	}

	// A canceled drill never hides the result before it.
	for i, id := range []string{"bkd1", "bkd2"} {
		d := BackupDrill{ID: id, BackupHistoryID: "finished", ResourceKind: BackupResourceKindDatabase, DatabaseName: "main", StartedAt: at.Add(time.Duration(i) * time.Hour).Format(time.RFC3339)}
		if err := db.StartBackupDrill(ctx, d); err != nil {
			t.Fatal(err)
		}
		d.Status = DrillStatusFailed
		if err := db.FinishBackupDrill(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	mark(RunKindDrill, "bkd2")
	if d, err := db.GetBackupDrill(ctx, "bkd2"); err != nil || d.Status != DrillStatusCanceled {
		t.Errorf("drill = %+v, %v", d, err)
	}
	latest, err := db.LatestBackupDrillsForDatabases(ctx, []string{"main"})
	if err != nil || latest["main"].ID != "bkd1" {
		t.Errorf("latest = %+v, %v", latest, err)
	}

	if err := db.MarkRunCanceled(ctx, RunKindBackup, "nope", at); err == nil {
		t.Error("marking an unknown run must fail")
	}
}

// seedDrill writes a drill of database main; day orders them and status canceled marks it.
func seedDrill(t *testing.T, db *DB, id, status string, day int) {
	t.Helper()
	ctx := context.Background()
	at := time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC)
	d := BackupDrill{ID: id, BackupHistoryID: "b", ResourceKind: BackupResourceKindDatabase, DatabaseName: "main", StartedAt: at.Format(time.RFC3339)}
	if err := db.StartBackupDrill(ctx, d); err != nil {
		t.Fatal(err)
	}
	if status == DrillStatusRunning {
		return
	}
	d.Status, d.FinishedAt = status, d.StartedAt
	if status == DrillStatusCanceled {
		d.Status = DrillStatusFailed
		if err := db.MarkRunCanceled(ctx, RunKindDrill, id, at); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.FinishBackupDrill(ctx, d); err != nil {
		t.Fatal(err)
	}
}

func drillIDs(t *testing.T, db *DB) string {
	t.Helper()
	drills, err := db.ListBackupDrills(context.Background(), "", "", "main", 50)
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 0, len(drills))
	for _, d := range drills {
		ids = append(ids, d.ID)
	}
	return strings.Join(ids, ",")
}

func TestCanceledDrillsNeverPushResultsOut(t *testing.T) {
	seed := func(t *testing.T) *DB {
		db := openTestDB(t)
		seedDrill(t, db, "old", DrillStatusFailed, 1)
		seedDrill(t, db, "result", DrillStatusPassed, 2)
		seedDrill(t, db, "stop1", DrillStatusCanceled, 3)
		seedDrill(t, db, "stop2", DrillStatusCanceled, 4)
		seedDrill(t, db, "now", DrillStatusRunning, 5)
		return db
	}
	t.Run("prune", func(t *testing.T) {
		db := seed(t)
		cutoff := time.Date(2026, 1, 4, 0, 0, 0, 0, time.UTC).Format(time.RFC3339)
		if n, err := db.PruneBackupDrills(context.Background(), cutoff); err != nil || n != 2 {
			t.Fatalf("pruned = %d, %v, want 2", n, err)
		}
		if got := drillIDs(t, db); got != "now,stop2,result" {
			t.Errorf("left = %s", got)
		}
	})
	t.Run("trim", func(t *testing.T) {
		db := seed(t)
		if n, err := db.TrimDatabaseDrills(context.Background(), 1); err != nil || n != 2 {
			t.Fatalf("trimmed = %d, %v, want 2", n, err)
		}
		if got := drillIDs(t, db); got != "now,stop2,result" {
			t.Errorf("left = %s", got)
		}
	})
}
