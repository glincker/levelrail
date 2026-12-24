package api

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/iac"
	"github.com/glincker/levelrail/internal/store"
)

const sqlSchedulesPath = "/api/v1/databases/main/sql-schedules"

func TestSQLSchedule_CreateRefusals(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	cases := []struct {
		name, path, body string
		want             int
		text             string
	}{
		{"read", "", `{"name":"a","sql":"select 1","cron":"0 3 * * *"}`, http.StatusCreated, `"writes":false`},
		{"same name", "", `{"name":"a","sql":"select 1","cron":"0 3 * * *"}`, http.StatusConflict, "already"},
		{"write on the read route", "", `{"name":"b","sql":"delete from t","cron":"0 3 * * *"}`, http.StatusBadRequest, "delete"},
		{"write without the name", "/write", `{"name":"b","sql":"delete from t","cron":"0 3 * * *"}`, http.StatusBadRequest, "confirm"},
		{"write with a wrong name", "/write", `{"name":"b","sql":"delete from t","cron":"0 3 * * *","confirm":"other"}`, http.StatusBadRequest, "confirm"},
		{"write", "/write", `{"name":"b","sql":"delete from t","cron":"0 3 * * *","confirm":"main"}`, http.StatusCreated, `"writes":true`},
		{"two statements", "/write", `{"name":"c","sql":"delete from t; drop table t","cron":"0 3 * * *","confirm":"main"}`, http.StatusBadRequest, "single statement"},
		{"bad cron", "", `{"name":"c","sql":"select 1","cron":"nope"}`, http.StatusBadRequest, "cron"},
		{"never runs", "", `{"name":"c","sql":"select 1","cron":"0 0 31 2 *"}`, http.StatusBadRequest, "never runs"},
		{"bad timezone", "", `{"name":"c","sql":"select 1","cron":"0 3 * * *","timezone":"Mars/Base"}`, http.StatusBadRequest, "timezone"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := viewerDo(t, rt, cookie, http.MethodPost, sqlSchedulesPath+tc.path, tc.body)
			if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.text) {
				t.Fatalf("status = %d, body = %s, want %d with %q", rec.Code, rec.Body.String(), tc.want, tc.text)
			}
		})
	}
}

func TestSQLSchedule_AccessPerCaller(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	bootstrapTestAdmin(t, db)
	alice := seedMatrixToken(t, db, "alice", []string{AbilityReadSensitive})
	mallory := seedMatrixToken(t, db, "mallory", []string{AbilityReadSensitive})
	s, err := db.CreateDatabaseSQLSchedule(context.Background(), store.DatabaseSQLSchedule{DatabaseName: "main", Name: "a",
		PrincipalType: store.PrincipalTypeToken, PrincipalID: "alice", SQL: "select 1", Cron: "0 3 * * *", Timezone: "UTC"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if code := matrixDo(rt, http.MethodPost, sqlSchedulesPath+"/write", bearer(alice)); code != http.StatusForbidden {
		t.Errorf("a reader reached the write route: %d", code)
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/runs"}, {http.MethodPost, "/pause"}, {http.MethodPost, "/resume"}, {http.MethodDelete, ""},
	} {
		if code := matrixDo(rt, c.method, sqlSchedulesPath+"/"+s.ID+c.path, bearer(mallory)); code != http.StatusNotFound {
			t.Errorf("%s %s by another caller = %d, want 404", c.method, c.path, code)
		}
	}
	if code := matrixDo(rt, http.MethodDelete, sqlSchedulesPath+"/"+s.ID, bearer(alice)); code != http.StatusNoContent {
		t.Errorf("delete by the creator = %d", code)
	}
}

// runDueSQL makes the schedule one minute due, runs one check and returns the schedule and its newest run.
func runDueSQL(t *testing.T, rt *Router, db *store.DB, s store.DatabaseSQLSchedule) (store.DatabaseSQLSchedule, store.DatabaseSQLRun) {
	t.Helper()
	ctx := context.Background()
	sched := newSQLScheduler(rt, rt.sqlSchedules())
	if err := sched.tick(ctx, s.LastDue.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	sched.wg.Wait()
	s, err := db.GetDatabaseSQLSchedule(ctx, "main", s.ID)
	if err != nil {
		t.Fatal(err)
	}
	runs, err := db.ListDatabaseSQLRuns(ctx, s.ID, 1)
	if err != nil || len(runs) != 1 {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
	return s, runs[0]
}

func TestSQLSchedule_RunOutcomes(t *testing.T) {
	const secretText = "duplicate key value (email)=(ada@example.test)"
	cases := []struct {
		name    string
		write   bool
		out     string
		fail    *docker.ExecExitError
		prepare func(t *testing.T, db *store.DB, userID string)
		status  string
		reason  string
		rows    int
		paused  bool
		// pausedWhy is the run's own reason when empty.
		pausedWhy string
		calls     int
	}{
		{name: "read", out: "id,name\n1,ada\n2,bob\n", status: store.SQLRunSucceeded, rows: 2, calls: 1},
		{name: "write without a result set", write: true, status: store.SQLRunSucceeded, rows: -1, calls: 1},
		{name: "database error text is not stored", write: true, fail: &docker.ExecExitError{ExitCode: 3, Stderr: "psql:<stdin>:3: ERROR:  " + secretText},
			status: store.SQLRunFailed, reason: sqlRunWhyDatabase, rows: -1, calls: 1},
		{name: "lost connection on a write", write: true, fail: &docker.ExecExitError{ExitCode: 137}, status: store.SQLRunUnknown, reason: sqlRunWhyUnknown, rows: -1, paused: true, pausedWhy: store.SQLSchedulePausedUnsure, calls: 1},
		{name: "asleep", prepare: func(t *testing.T, db *store.DB, _ string) {
			if ok, err := db.SleepDatabase(context.Background(), "main", false, time.Now()); err != nil || !ok {
				t.Fatalf("sleep = %v, %v", ok, err)
			}
		}, status: store.SQLRunSkipped, reason: sqlRunWhyAsleep, rows: -1},
		{name: "creator gone", write: true, prepare: func(t *testing.T, db *store.DB, id string) {
			if err := db.DeleteUser(context.Background(), id); err != nil {
				t.Fatal(err)
			}
		}, status: store.SQLRunSkipped, reason: "the creator no longer exists", rows: -1, paused: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
			user := storeUserWithAbilitiesForTest(t, db, "owner@example.test", []string{AbilityRoot})
			fake.out, fake.fail = tc.out, tc.fail
			stmt := "select id, name from users"
			if tc.write {
				stmt = "delete from users"
			}
			s, err := db.CreateDatabaseSQLSchedule(context.Background(), store.DatabaseSQLSchedule{DatabaseName: "main", Name: "a",
				PrincipalType: store.PrincipalTypeUser, PrincipalID: user.ID, SQL: stmt, Writes: tc.write, Cron: "* * * * *", Timezone: "UTC"}, 5)
			if err != nil {
				t.Fatal(err)
			}
			if tc.prepare != nil {
				tc.prepare(t, db, user.ID)
			}
			s, run := runDueSQL(t, rt, db, s)
			rows := -1
			if run.RowCount != nil {
				rows = *run.RowCount
			}
			if run.Status != tc.status || run.Reason != tc.reason || rows != tc.rows || run.FinishedAt.IsZero() {
				t.Errorf("run = %+v (rows %d)", run, rows)
			}
			why := cmp.Or(tc.pausedWhy, tc.reason)
			if s.Enabled == tc.paused || (tc.paused && s.PausedReason != why) {
				t.Errorf("enabled = %v, paused reason = %q", s.Enabled, s.PausedReason)
			}
			if fake.calls != tc.calls {
				t.Errorf("statements sent = %d, want %d", fake.calls, tc.calls)
			}
			stored, _ := json.Marshal(run)
			if strings.Contains(string(stored), "ada@example.test") {
				t.Errorf("database text was stored: %s", stored)
			}
		})
	}
}

func TestSQLSchedule_DemotedCreatorLosesOnlyWrites(t *testing.T) {
	rt, db := newTestRouter(t)
	reader := storeUserWithAbilitiesForTest(t, db, "reader@example.test", []string{AbilityReadSensitive})
	s := store.DatabaseSQLSchedule{DatabaseName: "main", PrincipalType: store.PrincipalTypeUser, PrincipalID: reader.ID}
	if err := rt.sqlScheduleRefusal(context.Background(), s); err != nil {
		t.Errorf("read by a reader refused: %v", err)
	}
	s.Writes = true
	if err := rt.sqlScheduleRefusal(context.Background(), s); err == nil {
		t.Error("write by a reader was allowed")
	}
}

func TestDueSQLRun(t *testing.T) {
	last := time.Date(2026, 5, 1, 3, 0, 0, 0, time.UTC)
	s := store.DatabaseSQLSchedule{ID: "s", Cron: "0 * * * *", Timezone: "UTC", LastDue: last}
	for _, tc := range []struct {
		name   string
		after  time.Duration
		status string
		due    time.Duration
	}{
		{"not yet", 59 * time.Minute, "", 0},
		{"on time", time.Hour, store.SQLRunRunning, time.Hour},
		{"only the newest of many", 5*time.Hour + time.Minute, store.SQLRunRunning, 5 * time.Hour},
		{"too late", 90 * time.Minute, store.SQLRunMissed, time.Hour},
		{"long outage", 24 * 365 * time.Hour, store.SQLRunRunning, 24 * 365 * time.Hour},
		{"long outage, between runs", 24*365*time.Hour + 30*time.Minute, store.SQLRunMissed, 24 * 365 * time.Hour},
	} {
		run, err := dueSQLRun(s, last.Add(tc.after), 10*time.Minute)
		switch {
		case err != nil:
			t.Errorf("%s: %v", tc.name, err)
		case run == nil:
			if tc.status != "" {
				t.Errorf("%s: nothing due", tc.name)
			}
		case run.Status != tc.status || !run.DueAt.Equal(last.Add(tc.due)):
			t.Errorf("%s: run = %+v", tc.name, run)
		}
	}
}

// seedDueSQL saves a schedule of a token as if it had been created before the refusals applied.
func seedDueSQL(t *testing.T, db *store.DB, token, stmt string, writes bool) store.DatabaseSQLSchedule {
	t.Helper()
	s, err := db.CreateDatabaseSQLSchedule(context.Background(), store.DatabaseSQLSchedule{DatabaseName: "main", Name: "seeded",
		PrincipalType: store.PrincipalTypeToken, PrincipalID: token, SQL: stmt, Writes: writes, Cron: "* * * * *", Timezone: "UTC"}, 5)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSQLSchedule_AgentsAndSessionLinksRefused(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	bootstrapTestAdmin(t, db)
	root := seedRootAPIToken(t, db, "tok_sql_pin", []string{AbilityRoot})
	link, minted := mintSessionLink(t, rt, nil, root)
	if minted.Code != http.StatusCreated {
		t.Fatalf("mint session link = %d %s", minted.Code, minted.Body)
	}
	pinned := sessionCookieFromRecorder(t, consumeSessionLinkRequest(t, rt, link.Token))
	if err := db.SaveAPIToken(context.Background(), store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("sql-agent"), Abilities: []string{AbilityRoot}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	s := seedDueSQL(t, db, "agent", "select 1", false)
	const body = `{"name":"a","sql":"select 1","cron":"0 3 * * *","confirm":"main"}`
	for _, path := range []string{"", "/write", "/" + s.ID + "/resume"} {
		if rec := viewerDo(t, rt, pinned, http.MethodPost, sqlSchedulesPath+path, body); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "regular API token") {
			t.Errorf("session link on %q = %d %s", path, rec.Code, rec.Body)
		}
		if code := matrixDo(rt, http.MethodPost, sqlSchedulesPath+path, bearer("sql-agent")); code != http.StatusForbidden {
			t.Errorf("agent on %q = %d, want 403", path, code)
		}
	}
	// The label alone, without an agent record, is enough for the check before each run.
	s, run := runDueSQL(t, rt, db, s)
	if run.Status != store.SQLRunSkipped || s.Enabled || !strings.Contains(s.PausedReason, "agent token") || fake.calls != 0 {
		t.Errorf("run of an agent token = %+v, schedule = %+v, sent %d", run, s, fake.calls)
	}
}

func TestSQLSchedule_MySQLChangesRefused(t *testing.T) {
	for engine, want := range map[string]int{store.EngineMySQL: http.StatusBadRequest, store.EngineMariaDB: http.StatusCreated} {
		rt, db, fake := newViewerTestRouter(t, engine)
		cookie := loginTestSession(t, rt, db)
		if rec := viewerDo(t, rt, cookie, http.MethodPost, sqlSchedulesPath+"/write", `{"name":"b","sql":"delete from t","cron":"0 3 * * *","confirm":"main"}`); rec.Code != want {
			t.Errorf("%s write = %d %s, want %d", engine, rec.Code, rec.Body, want)
		}
		if rec := viewerDo(t, rt, cookie, http.MethodPost, sqlSchedulesPath, `{"name":"a","sql":"select 1","cron":"0 3 * * *"}`); rec.Code != http.StatusCreated {
			t.Errorf("%s read = %d %s", engine, rec.Code, rec.Body)
		}
		if engine == store.EngineMySQL {
			seedMatrixToken(t, db, "root", []string{AbilityRoot})
			if _, run := runDueSQL(t, rt, db, seedDueSQL(t, db, "root", "delete from t", true)); run.Status != store.SQLRunFailed || fake.calls != 0 {
				t.Errorf("stored MySQL change = %+v, sent %d", run, fake.calls)
			}
		}
	}
}

func TestSQLSchedule_LockedStackSkipsChanges(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	seedMatrixToken(t, db, "root", []string{AbilityRoot})
	stack, err := db.CreateStack(ctx, store.StackRecord{Name: "infra", Scope: store.StackScopeInstall, DriftPolicy: stackDriftLock, CreatedBy: "t"}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if err := db.UpsertStackResource(ctx, store.StackLedgerEntry{StackID: stack.ID, Kind: string(iac.KindDatabase), Key: ledgerKeyOf(iac.KindDatabase, "main")}); err != nil {
		t.Fatal(err)
	}
	s, run := runDueSQL(t, rt, db, seedDueSQL(t, db, "root", "delete from t", true))
	if run.Status != store.SQLRunSkipped || !strings.Contains(run.Reason, "stack infra") || !s.Enabled || fake.calls != 0 {
		t.Errorf("run = %+v, enabled = %v, sent %d", run, s.Enabled, fake.calls)
	}
	if err := db.DeleteDatabaseSQLSchedule(ctx, "main", s.ID); err != nil {
		t.Fatal(err)
	}
	if _, run := runDueSQL(t, rt, db, seedDueSQL(t, db, "root", "select 1", false)); run.Status == store.SQLRunSkipped {
		t.Errorf("a read was held by the lock: %+v", run)
	}
}

// brokenSQLStore fails the first calls of the two steps that close runs.
type brokenSQLStore struct {
	SQLScheduleStore
	finish, interrupt int
}

func (b *brokenSQLStore) FinishDatabaseSQLRun(ctx context.Context, run store.DatabaseSQLRun, keep int) error {
	if b.finish--; b.finish >= 0 {
		return errors.New("disk full")
	}
	return b.SQLScheduleStore.FinishDatabaseSQLRun(ctx, run, keep)
}

func (b *brokenSQLStore) InterruptDatabaseSQLRuns(ctx context.Context, now time.Time, active []string) ([]store.InterruptedSQLRun, error) {
	if b.interrupt--; b.interrupt >= 0 {
		return nil, errors.New("disk full")
	}
	return b.SQLScheduleStore.InterruptDatabaseSQLRuns(ctx, now, active)
}

func TestSQLSchedule_StoreFailuresAreRetried(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	seedMatrixToken(t, db, "root", []string{AbilityRoot})
	s := seedDueSQL(t, db, "root", "delete from t", true)
	sched := newSQLScheduler(rt, &brokenSQLStore{SQLScheduleStore: rt.sqlSchedules(), finish: 1, interrupt: 1})
	newest := func() store.DatabaseSQLRun {
		t.Helper()
		runs, err := db.ListDatabaseSQLRuns(ctx, s.ID, 1)
		if err != nil {
			t.Fatal(err)
		}
		if len(runs) == 0 {
			return store.DatabaseSQLRun{}
		}
		return runs[0]
	}
	at := s.LastDue.Add(time.Minute)
	if err := sched.tick(ctx, at); err == nil || newest().ID != "" || fake.calls != 0 {
		t.Fatalf("claimed before stale runs were closed: err = %v, run = %+v", err, newest())
	}
	if err := sched.tick(ctx, at); err != nil {
		t.Fatal(err)
	}
	sched.wg.Wait()
	if run := newest(); run.Status != store.SQLRunRunning || fake.calls != 1 {
		t.Fatalf("after a failed save: run = %+v, sent %d", run, fake.calls)
	}
	// Same time, so nothing new is due: this check only saves the outcome that was kept.
	if err := sched.tick(ctx, at); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetDatabaseSQLSchedule(ctx, "main", s.ID)
	if run := newest(); err != nil || run.Status != store.SQLRunSucceeded || !got.Enabled || len(sched.active)+len(sched.unsaved) != 0 {
		t.Errorf("after the retry: run = %+v, enabled = %v, err = %v", run, got.Enabled, err)
	}
}

// The process that sent an abandoned change never audited it, so closing the run has to.
func TestSQLSchedule_AbandonedChangeIsAudited(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	seedMatrixToken(t, db, "root", []string{AbilityRoot})
	for _, tc := range []struct {
		stmt   string
		writes bool
		want   int
	}{{"select 1", false, 0}, {"delete from t", true, 1}} {
		s := seedDueSQL(t, db, "root", tc.stmt, tc.writes)
		at := s.LastDue.Add(time.Minute)
		if _, ok, err := db.ClaimDatabaseSQLRun(ctx, store.DatabaseSQLRun{ScheduleID: s.ID, DueAt: at, StartedAt: at, Status: store.SQLRunRunning}, 5); err != nil || !ok {
			t.Fatalf("claim = %v, %v", ok, err)
		}
		sched := newSQLScheduler(rt, rt.sqlSchedules())
		// The second check finds nothing left to close, so it must not audit again.
		for range 2 {
			if err := sched.tick(ctx, at); err != nil {
				t.Fatal(err)
			}
		}
		entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
		if err != nil {
			t.Fatal(err)
		}
		var got []store.AuditEntry
		for _, e := range entries {
			if strings.Contains(e.Path, s.ID) {
				got = append(got, e)
			}
		}
		if len(got) != tc.want {
			t.Fatalf("%q: audit entries = %+v, want %d", tc.stmt, got, tc.want)
		}
		if tc.want == 1 && (got[0].ActorID != "root" || got[0].StatusCode != http.StatusServiceUnavailable) {
			t.Errorf("audit entry = %+v", got[0])
		}
		if err := db.DeleteDatabaseSQLSchedule(ctx, "main", s.ID); err != nil {
			t.Fatal(err)
		}
	}
}

type brokenGrantRoles struct{ RoleStore }

func (brokenGrantRoles) UserHasRoleGrants(context.Context, string) (bool, error) {
	return false, errors.New("disk full")
}

// A failed lookup says nothing about the creator, so it must not switch the schedule off.
func TestSQLSchedule_FailedCreatorLookupSkipsWithoutPausing(t *testing.T) {
	breakGrants := func(_ *testing.T, rt *Router, _ *store.DB) { rt.roles = brokenGrantRoles{rt.roles} }
	breakDisabled := func(t *testing.T, rt *Router, db *store.DB) {
		if _, err := db.ExecContext(context.Background(), `ALTER TABLE theauth_account_states RENAME TO gone_states`); err != nil {
			t.Fatal(err)
		}
		if _, err := rt.readAccountDisabled(context.Background(), "x"); err == nil {
			t.Fatal("the disabled lookup still works")
		}
	}
	for _, tc := range []struct {
		name, principal string
		breakIt         func(*testing.T, *Router, *store.DB)
	}{
		{"user, disabled flag", store.PrincipalTypeUser, breakDisabled},
		{"token, disabled flag", store.PrincipalTypeToken, breakDisabled},
		{"token, owner grants", store.PrincipalTypeToken, breakGrants},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
			ctx := context.Background()
			user := storeUserWithAbilitiesForTest(t, db, "owner@example.test", []string{AbilityRoot})
			id := user.ID
			if tc.principal == store.PrincipalTypeToken {
				id = "owned"
				if err := db.SaveAPIToken(ctx, store.APIToken{ID: id, Name: id, TokenHash: hashToken("sql-owned"), Abilities: []string{AbilityRoot}, OwnerUserID: user.ID}); err != nil {
					t.Fatal(err)
				}
			}
			s, err := db.CreateDatabaseSQLSchedule(ctx, store.DatabaseSQLSchedule{DatabaseName: "main", Name: "a", PrincipalType: tc.principal, PrincipalID: id,
				SQL: "delete from t", Writes: true, Cron: "* * * * *", Timezone: "UTC"}, 5)
			if err != nil {
				t.Fatal(err)
			}
			tc.breakIt(t, rt, db)
			s, run := runDueSQL(t, rt, db, s)
			if run.Status != store.SQLRunSkipped || run.Reason != sqlRunWhyCheck || !s.Enabled || fake.calls != 0 {
				t.Errorf("run = %+v, enabled = %v, reason = %q, sent %d", run, s.Enabled, s.PausedReason, fake.calls)
			}
		})
	}
}
