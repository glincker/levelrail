package store

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestDBUpgradeRunLifecycle(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	run := DBUpgradeRun{
		ID: "dbu_1", DatabaseName: "main", Engine: EnginePostgres, FromVersion: "16.4", ToVersion: "16.11",
		Kind: "patch", Source: DBUpgradeSourceAuto, State: DBUpgradeStatePending, VerifyAfter: true,
		RevertOnFailure: true, Notify: []string{"chn_a"}, CreatedAt: "2026-10-05T00:00:00Z",
	}
	if err := db.CreateDBUpgradeRun(ctx, run); err != nil {
		t.Fatalf("CreateDBUpgradeRun() error = %v", err)
	}
	active, err := db.ListActiveDBUpgradeRuns(ctx)
	if err != nil || len(active) != 1 {
		t.Fatalf("ListActiveDBUpgradeRuns() = %v, %v, want one", active, err)
	}

	run.State = DBUpgradeStateReverted
	run.RevertPath = "image"
	run.Reason = "health check failed"
	run.Timings = map[string]string{"pending": "2026-10-05T00:00:00Z"}
	run.FinishedAt = "2026-10-05T00:10:00Z"
	if err := db.UpdateDBUpgradeRun(ctx, run); err != nil {
		t.Fatalf("UpdateDBUpgradeRun() error = %v", err)
	}
	got, err := db.GetDBUpgradeRun(ctx, "dbu_1")
	if err != nil {
		t.Fatalf("GetDBUpgradeRun() error = %v", err)
	}
	if got.State != DBUpgradeStateReverted || got.RevertPath != "image" || !got.VerifyAfter || len(got.Notify) != 1 || got.Timings["pending"] == "" {
		t.Errorf("got %+v", got)
	}
	if active, _ := db.ListActiveDBUpgradeRuns(ctx); len(active) != 0 {
		t.Errorf("active after finish = %d, want 0", len(active))
	}
	if list, _ := db.ListDBUpgradeRuns(ctx, "main", 10); len(list) != 1 {
		t.Errorf("ListDBUpgradeRuns() = %d rows, want 1", len(list))
	}
	if _, err := db.GetDBUpgradeRun(ctx, "nope"); !errors.Is(err, ErrDBUpgradeRunNotFound) {
		t.Errorf("GetDBUpgradeRun(missing) error = %v", err)
	}
	if err := db.UpdateDBUpgradeRun(ctx, DBUpgradeRun{ID: "nope", State: DBUpgradeStateFailed}); !errors.Is(err, ErrDBUpgradeRunNotFound) {
		t.Errorf("UpdateDBUpgradeRun(missing) error = %v", err)
	}
}

func TestDBUpgradeRunRejectsUnknownState(t *testing.T) {
	db := openTestDB(t)
	err := db.CreateDBUpgradeRun(context.Background(), DBUpgradeRun{
		ID: "dbu_x", DatabaseName: "main", Engine: EnginePostgres, FromVersion: "16", ToVersion: "16.1",
		Kind: "patch", Source: DBUpgradeSourceAuto, State: "reverting", CreatedAt: "2026-10-05T00:00:00Z",
	})
	if err == nil {
		t.Fatal("CreateDBUpgradeRun() with an unknown state succeeded, want a CHECK failure")
	}
}

func TestDBUpgradePolicyDefaultAndOverride(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	def, found, err := db.GetDBUpgradePolicy(ctx, DBUpgradePlatformDefault)
	if err != nil || !found {
		t.Fatalf("platform default missing: %v, %v", found, err)
	}
	if def.AutoUpgrade != DBAutoUpgradeOff || !def.BackupBefore || !def.VerifyAfter || !def.RevertOnFailure || def.WindowDuration != 2*time.Hour {
		t.Errorf("seeded default = %+v", def)
	}

	if _, found, _ := db.GetDBUpgradePolicy(ctx, "main"); found {
		t.Fatal("main has a policy before one was saved")
	}
	p := DBUpgradePolicy{
		DatabaseName: "main", AutoUpgrade: DBAutoUpgradePatch, WindowCron: "0 2 * * *", WindowDuration: time.Hour,
		WindowTimezone: "Europe/Berlin", VerifyAfter: true, RevertOnFailure: false, Notify: []string{"chn_1"},
		UpdatedBy: "admin", UpdatedAt: "2026-10-05T00:00:00Z",
	}
	if err := db.SaveDBUpgradePolicy(ctx, p); err != nil {
		t.Fatalf("SaveDBUpgradePolicy() error = %v", err)
	}
	got, found, err := db.GetDBUpgradePolicy(ctx, "main")
	if err != nil || !found {
		t.Fatalf("GetDBUpgradePolicy() = %v, %v", found, err)
	}
	if got.AutoUpgrade != DBAutoUpgradePatch || got.WindowTimezone != "Europe/Berlin" || got.RevertOnFailure || !got.BackupBefore || len(got.Notify) != 1 {
		t.Errorf("saved policy = %+v", got)
	}
	if list, _ := db.ListDBUpgradePolicies(ctx); len(list) != 2 {
		t.Errorf("ListDBUpgradePolicies() = %d, want 2", len(list))
	}
	if err := db.DeleteDBUpgradePolicy(ctx, "main"); err != nil {
		t.Fatalf("DeleteDBUpgradePolicy() error = %v", err)
	}
	if _, found, _ := db.GetDBUpgradePolicy(ctx, "main"); found {
		t.Error("policy still present after delete")
	}
	if err := db.DeleteDBUpgradePolicy(ctx, DBUpgradePlatformDefault); err == nil {
		t.Error("deleting the platform default succeeded")
	}
}

func TestCreateDBUpgradeRunRefusesSecondActive(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	run := func(id, name string) DBUpgradeRun {
		return DBUpgradeRun{ID: id, DatabaseName: name, Engine: EnginePostgres, FromVersion: "16.4", ToVersion: "16.11",
			Kind: "patch", Source: DBUpgradeSourceManual, State: DBUpgradeStatePending, CreatedAt: "2026-10-05T00:00:00Z"}
	}
	errs := make(chan error, 8)
	for i := range cap(errs) {
		go func() { errs <- db.CreateDBUpgradeRun(ctx, run(fmt.Sprintf("dbu_%d", i), "main")) }()
	}
	created := 0
	for range cap(errs) {
		switch err := <-errs; {
		case err == nil:
			created++
		case !errors.Is(err, ErrDBUpgradeActive):
			t.Errorf("second run = %v, want ErrDBUpgradeActive", err)
		}
	}
	if created != 1 {
		t.Fatalf("created %d active runs, want 1", created)
	}
	if err := db.CreateDBUpgradeRun(ctx, run("dbu_other", "other")); err != nil {
		t.Errorf("another database: %v", err)
	}
	active, err := db.ListActiveDBUpgradeRuns(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range active {
		r.State = DBUpgradeStateFailed
		if err := db.UpdateDBUpgradeRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.CreateDBUpgradeRun(ctx, run("dbu_next", "main")); err != nil {
		t.Errorf("after the first finished: %v", err)
	}
}

func TestUpgradesRefusedWhileDatabaseMoves(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := "2026-10-05T00:00:00Z"
	old := MajorUpgrade{ID: "mu_old", DatabaseName: "main", FromVersion: "15", ToVersion: "16", StartedAt: now}
	if err := db.StartMajorUpgrade(ctx, old); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishMajorUpgrade(ctx, old.ID, BackupStatusSucceeded, "", now); err != nil {
		t.Fatal(err)
	}
	move := NodeMove{ID: "mv_1", Kind: NodeMoveKindDatabase, Resource: "main", FromNodeID: "a", ToNodeID: "b", Phase: "preflight", StartedAt: now, UpdatedAt: now}
	if err := db.CreateNodeMove(ctx, move); err != nil {
		t.Fatal(err)
	}
	start := func(id, name string) error {
		return db.CreateDBUpgradeRun(ctx, DBUpgradeRun{ID: id, DatabaseName: name, Engine: EnginePostgres, FromVersion: "16.4", ToVersion: "16.11",
			Kind: "patch", Source: DBUpgradeSourceAuto, State: DBUpgradeStatePending, CreatedAt: now})
	}
	for what, err := range map[string]error{
		"run":      start("dbu_1", "main"),
		"major":    db.StartMajorUpgrade(ctx, MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: now}),
		"rollback": db.ReopenMajorUpgradeForRollback(ctx, old),
	} {
		if !errors.Is(err, ErrDatabaseMoving) {
			t.Errorf("%s while moving = %v, want ErrDatabaseMoving", what, err)
		}
	}
	if err := start("dbu_2", "other"); err != nil {
		t.Errorf("another database: %v", err)
	}
	move.Status = NodeMoveStatusSucceeded
	if err := db.SaveNodeMove(ctx, move); err != nil {
		t.Fatal(err)
	}
	if err := db.ReopenMajorUpgradeForRollback(ctx, old); err != nil {
		t.Errorf("rollback after the move: %v", err)
	}
	if running, err := db.ListRunningMajorUpgrades(ctx); err != nil || len(running) != 1 {
		t.Errorf("a rollback must show as running: %v, %v", running, err)
	}
}

func TestDatabaseStaysPutDuringAnUpgrade(t *testing.T) {
	const at = "2026-10-05T00:00:00Z"
	run := DBUpgradeRun{ID: "dbu_1", DatabaseName: "main", Engine: EnginePostgres, FromVersion: "16.1", ToVersion: "16.2", Kind: "patch",
		Source: DBUpgradeSourceManual, State: DBUpgradeStateUpgrading, NodeID: "n1", CreatedAt: at}
	major := MajorUpgrade{ID: "mu_1", DatabaseName: "main", FromVersion: "16", ToVersion: "17", StartedAt: at}
	tests := map[string]struct {
		start, finish func(ctx context.Context, db *DB) error
	}{
		"patch": {
			func(ctx context.Context, db *DB) error { return db.CreateDBUpgradeRun(ctx, run) },
			func(ctx context.Context, db *DB) error {
				done := run
				done.State = DBUpgradeStateSucceeded
				return db.UpdateDBUpgradeRun(ctx, done)
			},
		},
		"major": {
			func(ctx context.Context, db *DB) error { return db.StartMajorUpgrade(ctx, major) },
			func(ctx context.Context, db *DB) error {
				return db.FinishMajorUpgrade(ctx, major.ID, BackupStatusSucceeded, "", at)
			},
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			db, ctx := openTestDB(t), context.Background()
			if err := errors.Join(
				db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "main", Engine: EnginePostgres, Version: "16.1"}),
				db.UpdateDatabaseNode(ctx, "main", "n1"),
			); err != nil {
				t.Fatal(err)
			}
			if slept, err := db.SleepDatabase(ctx, "main", false, time.Unix(0, 0)); err != nil || !slept {
				t.Fatalf("sleep = %v, %v", slept, err)
			}
			if err := tt.start(ctx, db); err != nil {
				t.Fatal(err)
			}
			if err := db.StartDatabaseUnlessUpgrading(ctx, "main"); !errors.Is(err, ErrDatabaseUpgradeActive) {
				t.Errorf("start = %v", err)
			}
			if woke, err := db.WakeDatabase(ctx, "main"); woke || !errors.Is(err, ErrDatabaseUpgradeActive) {
				t.Errorf("wake = %v, %v", woke, err)
			}
			if err := db.UpdateDatabaseNode(ctx, "main", "n2"); !errors.Is(err, ErrDatabaseUpgradeActive) {
				t.Errorf("move = %v", err)
			}
			if err := db.UpdateDatabaseNode(ctx, "main", "n1"); err != nil {
				t.Errorf("keeping the same server = %v", err)
			}
			if d, err := db.GetDesiredDatabase(ctx, "main"); err != nil || !d.Suspended || d.NodeID != "n1" {
				t.Fatalf("database = %+v, %v, want it stopped on n1", d, err)
			}
			if err := tt.finish(ctx, db); err != nil {
				t.Fatal(err)
			}
			if woke, err := db.WakeDatabase(ctx, "main"); err != nil || !woke {
				t.Errorf("wake after the upgrade = %v, %v", woke, err)
			}
			if err := db.UpdateDatabaseNode(ctx, "main", "n2"); err != nil {
				t.Errorf("move after the upgrade = %v", err)
			}
		})
	}
}

func TestOpenDBUpgradeRunsGetTheirServerOnMigration(t *testing.T) {
	ctx, path := context.Background(), filepath.Join(t.TempDir(), "state.db")
	old, err := Open(ctx, path, WithMigrationCeiling(4029))
	if err != nil {
		t.Fatal(err)
	}
	insert := `INSERT INTO db_upgrade_runs (id, database_name, engine, from_version, to_version, kind, source, state, created_at)
		VALUES (?, ?, 'postgres', '16.1', '16.2', 'patch', 'auto', ?, '2026-10-05T00:00:00Z')`
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO desired_databases (name, engine, version, node_id, created_at, updated_at) VALUES ('main', 'postgres', '16.1', 'n1', '2026-10-01T00:00:00Z', '2026-10-01T00:00:00Z')`, nil},
		{insert, []any{"open", "main", "verifying"}},
		{insert, []any{"gone", "deleted", "verifying"}},
	} {
		if _, err := old.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := old.Close(); err != nil {
		t.Fatal(err)
	}
	db, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	for id, want := range map[string]string{"open": "n1", "gone": ""} {
		if run, err := db.GetDBUpgradeRun(ctx, id); err != nil || run.NodeID != want {
			t.Errorf("run %s server = %q, %v, want %q", id, run.NodeID, err, want)
		}
	}
}
