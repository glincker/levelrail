package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

type cutOffFixture struct {
	t   *testing.T
	db  *DB
	ctx context.Context
}

func newCutOffFixture(t *testing.T) cutOffFixture {
	t.Helper()
	f := cutOffFixture{t: t, db: openTestDB(t), ctx: context.Background()}
	// Only the run rows and the apps matter here.
	f.exec(`PRAGMA foreign_keys = OFF`)
	return f
}

func (f cutOffFixture) must(err error) {
	f.t.Helper()
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f cutOffFixture) exec(q string, args ...any) {
	f.t.Helper()
	_, err := f.db.ExecContext(f.ctx, q, args...)
	f.must(err)
}

func (f cutOffFixture) app(name, node string, suspended bool) {
	f.t.Helper()
	f.must(f.db.SaveDesiredService(f.ctx, DesiredService{Name: name, Image: "x:1", NodeID: node}))
	f.must(f.db.UpdateServiceNode(f.ctx, name, node))
	f.must(f.db.UpdateServiceSuspended(f.ctx, name, suspended))
}

// backups adds a whole volume backup "b" and a backup of one database file "sqlite".
func (f cutOffFixture) backups() {
	f.t.Helper()
	for id, key := range map[string]string{"b": "volumes/shop/uploads/1.tar.zst", "sqlite": "volumes/shop/uploads/2.db.zst.age"} {
		f.must(f.db.StartBackupHistory(f.ctx, BackupHistory{ID: id, ResourceKind: BackupResourceKindVolume, ServiceName: "shop", VolumeName: "uploads", TargetID: "t", ObjectKey: key, StartedAt: cutOffAt}))
	}
}

func (f cutOffFixture) restore(id, app, backup string) {
	f.t.Helper()
	f.must(f.db.StartRestoreHistory(f.ctx, RestoreHistory{ID: id, ResourceKind: BackupResourceKindVolume, ServiceName: app, VolumeName: "uploads", BackupHistoryID: backup, StartedAt: cutOffAt}))
}

func (f cutOffFixture) restart() {
	f.t.Helper()
	_, err := f.db.RecoverInterruptedRuns(f.ctx, time.Now())
	f.must(err)
}

func (f cutOffFixture) waiting(app string) []InterruptedWork {
	f.t.Helper()
	works, err := f.db.ListInterruptedWork(f.ctx, app)
	f.must(err)
	return works
}

// cutOffAt is after every test app was created, or the work would count as that of an older app with its name.
const cutOffAt = "2099-01-01T10:00:00Z"

func TestSettleCutOffMoves(t *testing.T) {
	done := func(name string) AppVolumeMoveStep {
		return AppVolumeMoveStep{Name: name, Status: BackupStatusSucceeded}
	}
	running := func(name string) AppVolumeMoveStep {
		return AppVolumeMoveStep{Name: name, Status: BackupStatusRunning}
	}
	for name, tc := range map[string]struct {
		node      string
		suspended bool
		steps     []AppVolumeMoveStep
		status    string
		waits     bool
	}{
		"before the stop":           {"node_a", false, nil, BackupStatusFailed, false},
		"stopped by hand, no step":  {"node_a", true, nil, BackupStatusFailed, false},
		"during the stop":           {"node_a", true, []AppVolumeMoveStep{running("stop_app")}, BackupStatusFailed, true},
		"during a copy":             {"node_a", true, []AppVolumeMoveStep{done("stop_app"), running("move_volume:v")}, BackupStatusFailed, true},
		"after the placement":       {"node_b", true, []AppVolumeMoveStep{done("stop_app"), running("update_placement")}, BackupStatusFailed, true},
		"started on the new server": {"node_b", false, []AppVolumeMoveStep{done("stop_app"), done("update_placement"), running("resume_app")}, BackupStatusSucceeded, false},
		"started on the old server": {"node_a", false, []AppVolumeMoveStep{done("stop_app"), running("resume_on_source")}, BackupStatusFailed, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCutOffFixture(t)
			f.app("shop", tc.node, tc.suspended)
			f.must(f.db.StartAppVolumeMove(f.ctx, AppVolumeMove{ID: "m1", ServiceName: "shop", FromNodeID: "node_a", ToNodeID: "node_b", StartedAt: cutOffAt}))
			f.must(f.db.UpdateAppVolumeMoveSteps(f.ctx, "m1", tc.steps))
			f.restart()
			// A second restart finds nothing left to settle.
			f.restart()
			m, err := f.db.GetAppVolumeMove(f.ctx, "m1")
			f.must(err)
			if m.Status != tc.status || m.FinishedAt == "" {
				t.Errorf("move = %+v", m)
			}
			for _, s := range m.Steps {
				if s.Status == BackupStatusRunning {
					t.Errorf("step %s still runs", s.Name)
				}
			}
			if got := len(f.waiting("shop")); (got == 1) != tc.waits {
				t.Errorf("waiting = %d, want %v", got, tc.waits)
			}
			svc, err := f.db.GetDesiredService(f.ctx, "shop")
			f.must(err)
			if svc.Suspended != tc.suspended || svc.NodeID != tc.node {
				t.Errorf("the restart changed the app: %+v", svc)
			}
		})
	}
}

func TestStartAppVolumeMove_OneAtATime(t *testing.T) {
	f := newCutOffFixture(t)
	move := func(id, app string) error {
		return f.db.StartAppVolumeMove(f.ctx, AppVolumeMove{ID: id, ServiceName: app, ToNodeID: "node_b", StartedAt: cutOffAt})
	}
	f.must(move("m1", "shop"))
	if err := move("m2", "shop"); !errors.Is(err, ErrAppVolumeMoveRunning) {
		t.Fatalf("second move error = %v", err)
	}
	f.must(move("m3", "blog"))
	f.must(f.db.FinishAppVolumeMove(f.ctx, "m1", BackupStatusFailed, "x", cutOffAt))
	f.must(move("m2", "shop"))
}

func TestInterruptedVolumeRestores(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "", true)
	f.app("blog", "", false)
	f.backups()
	restore := func(id, app string) { f.restore(id, app, "b") }
	restore("r1", "shop")
	restore("r2", "blog")
	f.restart()
	got := f.waiting("")
	if len(got) != 1 || got[0].ID != "r1" || got[0].VolumeName != "uploads" {
		t.Fatalf("waiting = %+v, want only the stopped app", got)
	}

	// One process works on it at a time, and a restart in the middle makes it wait again.
	f.must(f.db.ClaimInterruptedRestore(f.ctx, "r1"))
	if open, err := f.db.ListUnfinishedVolumeRestores(f.ctx); err != nil || len(open) != 1 || open[0].Waiting {
		t.Errorf("unfinished = %+v, %v, want one that only runs", open, err)
	}
	if err := f.db.ClaimInterruptedRestore(f.ctx, "r1"); !errors.Is(err, ErrInterruptedWorkChanged) {
		t.Fatalf("second claim error = %v", err)
	}
	restore("r3", "shop")
	if busy, err := f.db.VolumeWorkRunning(f.ctx, "shop"); err != nil || !busy || len(f.waiting("shop")) != 0 {
		t.Fatalf("busy = %v, %v", busy, err)
	}
	f.restart()
	if got = f.waiting("shop"); len(got) != 1 || got[0].ID != "r1" || got[0].LaterRestoreID != "" {
		t.Fatalf("waiting = %+v, want the restore that saw the first files", got)
	}

	// A later good restore settles the files, not the stopped app.
	restore("r4", "shop")
	f.must(f.db.FinishRestoreHistory(f.ctx, "r4", BackupStatusSucceeded, "", cutOffAt))
	if got = f.waiting("shop"); len(got) != 1 || got[0].LaterRestoreID != "r4" {
		t.Fatalf("waiting = %+v", got)
	}
	open, err := f.db.ListUnfinishedVolumeRestores(f.ctx)
	f.must(err)
	if len(open) != 1 || open[0] != (UnfinishedVolumeRestore{App: "shop", VolumeName: "uploads", Waiting: true}) {
		t.Errorf("unfinished = %+v", open)
	}

	// One that is cut off after the good one is a new item: its volume is half filled again.
	restore("r5", "shop")
	f.restart()
	restore("r6", "shop")
	f.restart()
	if got = f.waiting("shop"); len(got) != 1 || got[0].ID != "r5" || got[0].LaterRestoreID != "" {
		t.Fatalf("waiting = %+v, want the first one cut off after the good restore", got)
	}
	f.restore("r7", "shop", "sqlite")
	f.must(f.db.FinishRestoreHistory(f.ctx, "r7", BackupStatusSucceeded, "", cutOffAt))
	if got = f.waiting("shop"); len(got) != 1 || got[0].ID != "r5" || got[0].LaterRestoreID != "" {
		t.Fatalf("waiting = %+v, a restored database file must not settle the volume", got)
	}

	f.must(f.db.EndInterruptedRestores(f.ctx, "shop", "uploads", "ended"))
	if got = f.waiting("shop"); len(got) != 0 {
		t.Errorf("still waiting: %+v", got)
	}
}

func TestInterruptedWork_StartedByHandStaysClosed(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "node_a", true)
	f.must(f.db.StartAppVolumeMove(f.ctx, AppVolumeMove{ID: "m1", ServiceName: "shop", FromNodeID: "node_a", ToNodeID: "node_b", StartedAt: cutOffAt}))
	f.must(f.db.UpdateAppVolumeMoveSteps(f.ctx, "m1", []AppVolumeMoveStep{{Name: "stop_app", Status: BackupStatusSucceeded}}))
	f.restart()
	if len(f.waiting("shop")) != 1 {
		t.Fatal("the cut off move is not listed")
	}
	f.exec(`INSERT INTO app_events (id, app_name, kind, title, created_at) VALUES ('e1', 'shop', ?, 'Started', '2099-01-01T11:00:00.000000000Z')`, AppEventResume)
	if got := f.waiting("shop"); len(got) != 0 {
		t.Errorf("an app started since must not be listed when it is stopped later: %+v", got)
	}
}

func TestVolumeWorkHoldsTheStart(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "node_a", true)
	f.backups()
	move := AppVolumeMove{ID: "m1", ServiceName: "shop", FromNodeID: "node_a", ToNodeID: "node_b", StartedAt: cutOffAt}
	held := func(when string) {
		t.Helper()
		if err := f.db.UpdateServiceSuspended(f.ctx, "shop", false); !errors.Is(err, ErrStartHeldByVolumeWork) {
			t.Errorf("start %s: error = %v", when, err)
		}
	}
	f.restore("r1", "shop", "b")
	held("while a restore runs")
	if err := f.db.StartAppVolumeMove(f.ctx, move); !errors.Is(err, ErrAppVolumeMoveRunning) {
		t.Errorf("move during a restore: error = %v", err)
	}
	f.restart()
	held("while a cut off restore waits")
	if err := f.db.StartAppVolumeMove(f.ctx, move); !errors.Is(err, ErrVolumeRestoreWaiting) {
		t.Errorf("move while a restore waits: error = %v", err)
	}
	if len(f.waiting("shop")) != 1 {
		t.Fatal("a refused start must not end the item")
	}
	f.must(f.db.EndInterruptedRestores(f.ctx, "shop", "", "decided"))
	f.must(f.db.StartAppVolumeMove(f.ctx, move))
	held("while a move runs")
	if err := f.db.StartRestoreHistory(f.ctx, RestoreHistory{ID: "r2", ResourceKind: BackupResourceKindVolume, ServiceName: "shop", VolumeName: "uploads", BackupHistoryID: "b", StartedAt: cutOffAt}); !errors.Is(err, ErrAppVolumeMoveRunning) {
		t.Errorf("restore during a move: error = %v", err)
	}
	f.must(f.db.UpdateServiceSuspended(WithVolumeWorkStart(f.ctx), "shop", false))
	// An app that is already up is not refused.
	f.must(f.db.UpdateServiceSuspended(f.ctx, "shop", false))
	if err := f.db.UpdateServiceSuspended(f.ctx, "gone", false); !errors.Is(err, ErrServiceNotFound) {
		t.Errorf("missing app: error = %v", err)
	}
}

func TestFinalDeleteEndsInterruptedWork(t *testing.T) {
	for name, tc := range map[string]struct {
		remove func(f cutOffFixture) error
		held   bool
	}{
		"hard delete": {func(f cutOffFixture) error { return f.db.DeleteDesiredService(f.ctx, "shop") }, false},
		"soft delete": {func(f cutOffFixture) error { return f.db.DeleteDesiredService(WithKeptRevisions(f.ctx), "shop") }, true},
		"purge": {func(f cutOffFixture) error {
			return errors.Join(f.db.DeleteDesiredService(WithKeptRevisions(f.ctx), "shop"), f.db.PurgeDeletedAppData(f.ctx, "shop"))
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newCutOffFixture(t)
			f.app("shop", "node_a", true)
			f.backups()
			f.must(f.db.StartAppVolumeMove(f.ctx, AppVolumeMove{ID: "m1", ServiceName: "shop", FromNodeID: "node_a", ToNodeID: "node_b", StartedAt: cutOffAt}))
			f.must(f.db.UpdateAppVolumeMoveSteps(f.ctx, "m1", []AppVolumeMoveStep{{Name: "stop_app", Status: BackupStatusSucceeded}}))
			f.restart()
			f.restore("r1", "shop", "b")
			f.restart()
			f.must(tc.remove(f))
			f.app("shop", "node_a", true)
			err := f.db.UpdateServiceSuspended(f.ctx, "shop", false)
			if errors.Is(err, ErrStartHeldByVolumeWork) != tc.held || (len(f.waiting("shop")) != 0) != tc.held {
				t.Errorf("start error = %v, waiting = %+v, want held %v", err, f.waiting("shop"), tc.held)
			}
		})
	}
}

func TestUndoKeepsAnUndecidedRestore(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "", true)
	f.backups()
	f.restore("r1", "shop", "b")
	f.restart()
	f.must(f.db.DeleteDesiredService(WithKeptRevisions(f.ctx), "shop"))
	if open, err := f.db.HasUndecidedRestore(f.ctx, "shop"); err != nil || !open {
		t.Fatalf("undecided = %v, %v, want one while the app is deleted", open, err)
	}
	f.app("shop", "", true)
	f.must(f.db.SaveApp(f.ctx, App{ID: "a2", Name: "shop", CreatedAt: "2100-01-01T00:00:00Z", UpdatedAt: "2100-01-01T00:00:00Z"}))
	f.must(f.db.UpdateServiceApp(f.ctx, "shop", "a2"))
	if got := f.waiting("shop"); len(got) != 0 {
		t.Fatalf("waiting = %+v, want none for a newer app", got)
	}
	f.must(f.db.KeepUndecidedRestores(f.ctx, "shop"))
	if err := f.db.UpdateServiceSuspended(f.ctx, "shop", false); !errors.Is(err, ErrStartHeldByVolumeWork) || len(f.waiting("shop")) != 1 {
		t.Errorf("start error = %v, waiting = %+v, want it held again", err, f.waiting("shop"))
	}
	f.exec(`UPDATE apps SET created_at = '2000-01-01T00:00:00Z' WHERE name = 'shop'`)
	f.must(f.db.KeepUndecidedRestores(f.ctx, "shop"))
	var at string
	f.must(f.db.QueryRowContext(f.ctx, `SELECT created_at FROM apps WHERE name = 'shop'`).Scan(&at))
	if at != "2000-01-01T00:00:00Z" {
		t.Errorf("created_at = %s, want an older date left alone", at)
	}
}

func TestCutOffRestoreKeepsItsProof(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "", true)
	f.must(f.db.StartRestoreHistory(f.ctx, RestoreHistory{ID: "r1", ResourceKind: BackupResourceKindVolume, ServiceName: "shop", VolumeName: "uploads", BackupHistoryID: "b", Error: VolumeRestoreDownloadingMessage, StartedAt: cutOffAt}))
	want := func(msg string) {
		t.Helper()
		var got string
		f.must(f.db.QueryRowContext(f.ctx, `SELECT error FROM restore_history WHERE id = 'r1'`).Scan(&got))
		if got != msg || len(f.waiting("shop")) != 1 {
			t.Errorf("error = %q, want %q and one waiting item", got, msg)
		}
	}
	f.restart()
	want(VolumeRestoreCutOffEarlyMessage)
	f.must(f.db.ClaimInterruptedRestore(f.ctx, "r1"))
	f.must(f.db.ReleaseInterruptedRestore(f.ctx, "r1", time.Now()))
	want(VolumeRestoreCutOffEarlyMessage)
	f.must(f.db.ClaimInterruptedRestore(f.ctx, "r1"))
	f.must(f.db.MarkVolumeRestoreChanging(f.ctx, "r1"))
	f.restart()
	want(VolumeRestoreCutOffMessage)
	if err := f.db.MarkVolumeRestoreChanging(f.ctx, "r1"); err == nil {
		t.Error("a restore that no longer runs must not go on to the volume")
	}
}

func TestRecoverInterruptedRuns_FailedSettleKeepsTheRestore(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "", true)
	f.backups()
	f.restore("r1", "shop", "b")
	f.exec(`CREATE TRIGGER no_settle BEFORE UPDATE ON restore_history WHEN NEW.error LIKE 'cut off%' BEGIN SELECT RAISE(FAIL, 'disk trouble'); END`)
	if _, err := f.db.RecoverInterruptedRuns(f.ctx, time.Now()); err == nil {
		t.Fatal("the failure is not reported")
	}
	f.exec(`DROP TRIGGER no_settle`)
	f.restart()
	if len(f.waiting("shop")) != 1 {
		t.Error("the restore was closed as a plain failure and is no longer listed")
	}
}

func TestRestoreHistoryRetentionKeepsWaitingRestores(t *testing.T) {
	f := newCutOffFixture(t)
	f.app("shop", "", true)
	f.backups()
	f.app("blog", "", false)
	f.restore("r1", "shop", "b")
	f.restore("r2", "blog", "b")
	f.restart()
	cutoff := time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)
	if n, err := f.db.RetentionCountOlder(f.ctx, RetentionRestoreHistory, cutoff); err != nil || n != 1 {
		t.Errorf("count = %d, %v, want 1", n, err)
	}
	if n, err := f.db.RetentionDeleteOlder(f.ctx, RetentionRestoreHistory, cutoff, 10); err != nil || n != 1 {
		t.Errorf("deleted = %d, %v, want 1", n, err)
	}
	if got := f.waiting("shop"); len(got) != 1 || got[0].ID != "r1" {
		t.Errorf("waiting = %+v", got)
	}
}
