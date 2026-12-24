package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func seedSQLSchedule(t *testing.T, db *DB, name string) DatabaseSQLSchedule {
	t.Helper()
	s, err := db.CreateDatabaseSQLSchedule(context.Background(), DatabaseSQLSchedule{DatabaseName: "shop", Name: name,
		PrincipalType: PrincipalTypeUser, PrincipalID: "alice", SQL: "select 1", Cron: "* * * * *", Timezone: "UTC"}, 2)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSQLRunClaims(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db, "shop")
	s := seedSQLSchedule(t, db, "a")
	due := s.LastDue.Add(time.Minute)
	claim := func(at time.Time) (DatabaseSQLRun, bool) {
		t.Helper()
		r, ok, err := db.ClaimDatabaseSQLRun(ctx, DatabaseSQLRun{ScheduleID: s.ID, DueAt: at, StartedAt: at, Status: SQLRunRunning}, 2)
		if err != nil {
			t.Fatal(err)
		}
		return r, ok
	}
	first, ok := claim(due)
	if !ok || first.Status != SQLRunRunning {
		t.Fatalf("first claim = %+v, %v", first, ok)
	}
	if _, ok := claim(due); ok {
		t.Fatal("one occurrence was claimed twice")
	}
	if r, ok := claim(due.Add(time.Minute)); !ok || r.Status != SQLRunSkipped || r.Reason == "" {
		t.Fatalf("overlapping claim = %+v, %v, want skipped with a reason", r, ok)
	}
	if err := db.PauseDatabaseSQLSchedule(ctx, "shop", s.ID, "why"); err != nil {
		t.Fatal(err)
	}
	if _, ok := claim(due.Add(2 * time.Minute)); ok {
		t.Fatal("a paused schedule was claimed")
	}
	if n, err := db.InterruptDatabaseSQLRuns(ctx, due, nil); err != nil || len(n) != 1 {
		t.Fatalf("interrupted = %+v, %v, want 1", n, err)
	}
	// A late outcome must not overwrite the interrupted run.
	first.Status = SQLRunSucceeded
	if err := db.FinishDatabaseSQLRun(ctx, first, 5); err != nil {
		t.Fatal(err)
	}
	runs, err := db.ListDatabaseSQLRuns(ctx, s.ID, 10)
	if err != nil || len(runs) != 2 || runs[1].Status != SQLRunInterrupted {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	resumeAt := due.Add(time.Hour)
	if err := db.ResumeDatabaseSQLSchedule(ctx, "shop", s.ID, resumeAt); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetDatabaseSQLSchedule(ctx, "shop", s.ID); err != nil || !got.Enabled || got.PausedReason != "" || !got.LastDue.Equal(resumeAt) {
		t.Fatalf("after resume = %+v, err = %v", got, err)
	}
}

func TestSQLScheduleLimitsAndDatabaseDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db, "shop")
	s := seedSQLSchedule(t, db, "a")
	dup := s
	if _, err := db.CreateDatabaseSQLSchedule(ctx, dup, 2); !errors.Is(err, ErrSQLScheduleExists) {
		t.Fatalf("same name = %v", err)
	}
	seedSQLSchedule(t, db, "b")
	dup.Name = "c"
	if _, err := db.CreateDatabaseSQLSchedule(ctx, dup, 2); !errors.Is(err, ErrSQLScheduleLimit) {
		t.Fatalf("over the cap = %v", err)
	}
	if _, _, err := db.ClaimDatabaseSQLRun(ctx, DatabaseSQLRun{ScheduleID: s.ID, DueAt: s.LastDue.Add(time.Minute), StartedAt: time.Now(), Status: SQLRunRunning}, 2); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredDatabase(ctx, "shop"); err != nil {
		t.Fatal(err)
	}
	runs, err := db.ListDatabaseSQLRuns(ctx, s.ID, 5)
	left, err2 := db.ListDatabaseSQLSchedules(ctx, "shop")
	if err != nil || err2 != nil || len(runs)+len(left) != 0 {
		t.Fatalf("left after database delete: %d schedules, %d runs, %v %v", len(left), len(runs), err, err2)
	}
	if _, err := db.CreateDatabaseSQLSchedule(ctx, dup, 2); !errors.Is(err, ErrDatabaseNotFound) {
		t.Fatalf("schedule on a deleted database = %v", err)
	}
}

// A change nobody confirmed must not be followed by a second one.
func TestSQLRunInDoubtPausesWrites(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db, "shop")
	for _, tc := range []struct {
		name   string
		writes bool
		status string // empty: the process died
		paused bool
	}{
		{"unknown write", true, SQLRunUnknown, true},
		{"interrupted write", true, SQLRunInterrupted, true},
		{"abandoned write", true, "", true},
		{"failed write", true, SQLRunFailed, false},
		{"abandoned read", false, "", false},
	} {
		s, err := db.CreateDatabaseSQLSchedule(ctx, DatabaseSQLSchedule{DatabaseName: "shop", Name: tc.name, Writes: tc.writes,
			PrincipalType: PrincipalTypeUser, PrincipalID: "alice", SQL: "select 1", Cron: "* * * * *", Timezone: "UTC"}, 9)
		if err != nil {
			t.Fatal(err)
		}
		at := s.LastDue.Add(time.Minute)
		run, ok, err := db.ClaimDatabaseSQLRun(ctx, DatabaseSQLRun{ScheduleID: s.ID, DueAt: at, StartedAt: at, Status: SQLRunRunning}, 5)
		if err != nil || !ok {
			t.Fatalf("%s: claim = %v, %v", tc.name, ok, err)
		}
		if n, err := db.InterruptDatabaseSQLRuns(ctx, at, []string{run.ID}); err != nil || len(n) != 0 {
			t.Fatalf("%s: an active run was closed: %+v, %v", tc.name, n, err)
		}
		if tc.status == "" {
			_, err = db.InterruptDatabaseSQLRuns(ctx, at, []string{"other"})
		} else {
			run.Status, run.FinishedAt = tc.status, at
			err = db.FinishDatabaseSQLRun(ctx, run, 5)
		}
		if err != nil {
			t.Fatal(err)
		}
		if s, err = db.GetDatabaseSQLSchedule(ctx, "shop", s.ID); err != nil || s.Enabled == tc.paused || (s.PausedReason == SQLSchedulePausedUnsure) != tc.paused {
			t.Errorf("%s: enabled = %v, reason = %q, err = %v", tc.name, s.Enabled, s.PausedReason, err)
		}
	}
}
