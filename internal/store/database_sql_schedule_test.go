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
	seedWatchDatabase(t, db)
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
	seedWatchDatabase(t, db)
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
	seedWatchDatabase(t, db)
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

func TestManualSQLRunClaims(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db)
	now := time.Now()
	finish := func(run DatabaseSQLRun, status string) {
		t.Helper()
		run.Status, run.FinishedAt = status, now
		if err := db.FinishDatabaseSQLRun(ctx, run, 5); err != nil {
			t.Fatal(err)
		}
	}
	for _, writes := range []bool{false, true} {
		s, err := db.CreateDatabaseSQLSchedule(ctx, DatabaseSQLSchedule{DatabaseName: "shop", Name: map[bool]string{false: "read", true: "write"}[writes], Writes: writes,
			PrincipalType: PrincipalTypeUser, PrincipalID: "alice", SQL: "select 1", Cron: "* * * * *", Timezone: "UTC"}, 5)
		if err != nil {
			t.Fatal(err)
		}
		run, err := db.ClaimManualDatabaseSQLRun(ctx, s.ID, now, 5)
		if err != nil || run.Status != SQLRunRunning {
			t.Fatalf("claim = %+v, %v", run, err)
		}
		if _, err := db.ClaimManualDatabaseSQLRun(ctx, s.ID, now, 5); !errors.Is(err, ErrSQLRunBusy) {
			t.Fatalf("claim during a run = %v, want busy", err)
		}
		if got, err := db.GetDatabaseSQLSchedule(ctx, "shop", s.ID); err != nil || !got.LastDue.Equal(s.LastDue) {
			t.Fatalf("last due moved from %v to %v, err %v", s.LastDue, got.LastDue, err)
		}
		// Paused by hand while the run is going: the reason stays, but the result is in doubt.
		if err := db.PauseDatabaseSQLSchedule(ctx, "shop", s.ID, "paused by hand"); err != nil {
			t.Fatal(err)
		}
		finish(run, SQLRunUnknown)
		_, err = db.ClaimManualDatabaseSQLRun(ctx, s.ID, now.Add(time.Second), 5)
		if errors.Is(err, ErrSQLRunInDoubt) != writes || (!writes && err != nil) {
			t.Fatalf("writes %v: claim after an unclear result = %v", writes, err)
		}
	}
	if _, err := db.ClaimManualDatabaseSQLRun(ctx, "gone", now, 5); !errors.Is(err, ErrSQLScheduleNotFound) {
		t.Fatalf("missing schedule = %v", err)
	}
}

func TestUpdateSQLScheduleDoesNotCatchUp(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db)
	s := seedSQLSchedule(t, db, "a")
	seedSQLSchedule(t, db, "b")
	later := s.LastDue.Add(time.Hour)
	update := func(change func(*DatabaseSQLSchedule)) (DatabaseSQLSchedule, error) {
		t.Helper()
		next, err := db.GetDatabaseSQLSchedule(ctx, "shop", s.ID)
		if err != nil {
			t.Fatal(err)
		}
		change(&next)
		err = db.UpdateDatabaseSQLSchedule(ctx, next, later)
		got, gerr := db.GetDatabaseSQLSchedule(ctx, "shop", s.ID)
		if gerr != nil {
			t.Fatal(gerr)
		}
		return got, err
	}
	if _, err := update(func(n *DatabaseSQLSchedule) { n.Name = "b" }); !errors.Is(err, ErrSQLScheduleExists) {
		t.Fatalf("taken name = %v", err)
	}
	if got, err := update(func(n *DatabaseSQLSchedule) { n.Name, n.SQL, n.Writes = "c", "drop table t", true }); err != nil || got.Name != "c" || got.SQL != "select 1" || got.Writes || !got.LastDue.Equal(s.LastDue) {
		t.Fatalf("rename = %+v, %v, want only the name changed", got, err)
	}
	if got, err := update(func(n *DatabaseSQLSchedule) { n.Cron = "0 3 * * *" }); err != nil || got.Cron != "0 3 * * *" || !got.LastDue.Equal(later) {
		t.Fatalf("new time = %+v, %v, want it to count from %v", got, err, later)
	}
	// s was read before the changes above, so saving it would undo them.
	if err := db.UpdateDatabaseSQLSchedule(ctx, s, later); !errors.Is(err, ErrSQLScheduleChanged) {
		t.Fatalf("change from an old read = %v", err)
	}
	s.ID = "gone"
	if err := db.UpdateDatabaseSQLSchedule(ctx, s, later); !errors.Is(err, ErrSQLScheduleNotFound) {
		t.Fatalf("change of a missing schedule = %v", err)
	}
}

func TestCountSQLRunFailures(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedWatchDatabase(t, db)
	s := seedSQLSchedule(t, db, "a")
	at := s.LastDue
	for i, tc := range []struct {
		status string
		want   int
	}{{SQLRunFailed, 1}, {SQLRunSucceeded, 0}, {SQLRunFailed, 1}, {SQLRunSkipped, 1}, {SQLRunTimedOut, 2}, {SQLRunFailed, 3}, {SQLRunFailed, 3}} {
		at = at.Add(time.Minute)
		run, ok, err := db.ClaimDatabaseSQLRun(ctx, DatabaseSQLRun{ScheduleID: s.ID, DueAt: at, StartedAt: at, Status: SQLRunRunning}, 20)
		if err != nil || !ok {
			t.Fatalf("claim %d = %v, %v", i, ok, err)
		}
		run.Status, run.FinishedAt = tc.status, at
		if err := db.FinishDatabaseSQLRun(ctx, run, 20); err != nil {
			t.Fatal(err)
		}
		if n, err := db.CountDatabaseSQLRunFailures(ctx, s.ID, 3); err != nil || n != tc.want {
			t.Errorf("after run %d (%s) = %d, %v, want %d", i, tc.status, n, err, tc.want)
		}
	}
}
