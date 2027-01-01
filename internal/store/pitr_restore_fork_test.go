package store

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func seedPITRRestore(t *testing.T, db *DB, database, id string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: database, Engine: "postgres", Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.StartPITRRestoreHistory(ctx, PITRRestoreHistory{ID: id, DatabaseName: database, StartedAt: "2999-01-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
}

func TestPITRForkMarks(t *testing.T) {
	ctx := context.Background()
	hold := func(db *DB) error { return db.HoldPITRRestore(ctx, "p1", "db-pg-data", "copy") }
	open := func(db *DB) error { return db.OpenPITRFork(ctx, "p1", "pg", "t1") }
	undo := func(db *DB) error { return db.UndoPITRFork(ctx, "p1", "pg", "t2") }
	settle := func(db *DB) error { return db.SettlePITRRestore(ctx, "p1", "t3") }
	for name, tc := range map[string]struct {
		steps           []func(*DB) error
		state, at, held string
		suspended       bool
	}{
		"started on the new data":       {[]func(*DB) error{hold, open}, PITRForkOpen, "t1", "db-pg-data", false},
		"promoted":                      {[]func(*DB) error{hold, open, settle}, PITRForkKept, "t3", "", false},
		"stopped to be rolled back":     {[]func(*DB) error{hold, open, undo}, PITRForkUndone, "t2", "db-pg-data", true},
		"rolled back":                   {[]func(*DB) error{hold, open, undo, settle}, PITRForkUndone, "t2", "", true},
		"rolled back before it started": {[]func(*DB) error{hold, undo, settle}, "", "", "", true},
	} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			seedPITRRestore(t, db, "pg", "p1")
			for i, step := range tc.steps {
				if err := step(db); err != nil {
					t.Fatalf("step %d: %v", i, err)
				}
			}
			h, err := db.GetPITRRestoreHistory(ctx, "p1")
			if err != nil {
				t.Fatal(err)
			}
			d, err := db.GetDesiredDatabase(ctx, "pg")
			if err != nil {
				t.Fatal(err)
			}
			if h.ForkState != tc.state || h.ForkedAt != tc.at || h.HeldVolume != tc.held || d.Suspended != tc.suspended {
				t.Errorf("got %+v suspended %v, want %+v", h, d.Suspended, tc)
			}
		})
	}
}

// The start and its mark are one write: a database must never come up on restored data unmarked.
func TestOpenPITRFork_MarksNothingWithoutTheDatabase(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	seedPITRRestore(t, db, "pg", "p1")
	if err := db.OpenPITRFork(ctx, "p1", "gone", "t1"); !errors.Is(err, ErrDatabaseNotFound) {
		t.Fatalf("error = %v, want ErrDatabaseNotFound", err)
	}
	if h, _ := db.GetPITRRestoreHistory(ctx, "p1"); h.ForkState != "" {
		t.Errorf("fork state = %q, want none", h.ForkState)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "pg", true); err != nil {
		t.Fatal(err)
	}
	if err := db.OpenPITRFork(ctx, "missing", "pg", "t1"); !errors.Is(err, ErrPITRRestoreHistoryNotFound) {
		t.Fatalf("error = %v, want ErrPITRRestoreHistoryNotFound", err)
	}
	if d, _ := db.GetDesiredDatabase(ctx, "pg"); !d.Suspended {
		t.Error("the database was started without a mark")
	}
	if err := db.DeleteDesiredDatabase(ctx, "pg"); err != nil {
		t.Fatal(err)
	}
	if err := db.HoldPITRRestore(ctx, "p1", "v", "s"); !errors.Is(err, ErrPITRRestoreHistoryNotFound) {
		t.Errorf("hold for a deleted database: error = %v, want ErrPITRRestoreHistoryNotFound", err)
	}
}

func TestHeldPITRRestoreBlocksTheDatabase(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	seedPITRRestore(t, db, "pg", "p1")
	seedPITRRestore(t, db, "other", "p2")
	must := func(errs ...error) {
		t.Helper()
		for _, err := range errs {
			if err != nil {
				t.Fatal(err)
			}
		}
	}
	suspended := func() bool {
		t.Helper()
		d, err := db.GetDesiredDatabase(ctx, "pg")
		must(err)
		return d.Suspended
	}
	must(db.UpdateDatabaseSuspended(ctx, "pg", true), db.UpdateDatabaseSuspended(ctx, "other", true),
		db.HoldPITRRestore(ctx, "p1", "db-pg-data", "db-pg-data-safety-1"),
		db.FinishPITRRestoreHistory(ctx, "p1", BackupStatusFailed, "restart", "2999-01-01T00:01:00Z"))

	err := db.StartDatabaseUnlessUpgrading(ctx, "pg")
	if !errors.Is(err, ErrDatabaseRestoreHeld) || !strings.Contains(err.Error(), "db-pg-data-safety-1") || !suspended() {
		t.Fatalf("start of a held database: error %v, stopped %v, want a refusal naming the copy", err, suspended())
	}
	must(db.StartDatabaseUnlessUpgrading(ctx, "other"))
	if err := db.StartMajorUpgrade(ctx, MajorUpgrade{ID: "mu_1", DatabaseName: "pg", StartedAt: "2999-01-01T00:02:00Z"}); !errors.Is(err, ErrDatabaseRestoreActive) {
		t.Errorf("major upgrade of a held database: error = %v, want ErrDatabaseRestoreActive", err)
	}

	// Once it ran on the new data the volume is whole, so a person may stop and start it.
	must(db.OpenPITRFork(ctx, "p1", "pg", "t1"), db.UpdateDatabaseSuspended(ctx, "pg", true), db.StartDatabaseUnlessUpgrading(ctx, "pg"))
	must(db.UndoPITRFork(ctx, "p1", "pg", "t2"))
	if err := db.StartDatabaseUnlessUpgrading(ctx, "pg"); !errors.Is(err, ErrDatabaseRestoreHeld) {
		t.Errorf("start during the rollback: error = %v, want ErrDatabaseRestoreHeld", err)
	}

	must(db.DeleteDesiredDatabase(ctx, "pg"), db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16"}),
		db.UpdateDatabaseSuspended(ctx, "pg", true), db.StartDatabaseUnlessUpgrading(ctx, "pg"))
}
