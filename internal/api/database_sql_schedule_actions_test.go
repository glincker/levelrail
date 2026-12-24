package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// startSQLRunner makes run now available without the loop's timer.
func startSQLRunner(rt *Router) *sqlScheduler {
	s := newSQLScheduler(rt, rt.sqlSchedules())
	s.launch = func(sched store.DatabaseSQLSchedule, run store.DatabaseSQLRun, by sqlRunBy, limits runtimesettings.SQLScheduleLimits) {
		s.start(context.Background(), sched, run, by, limits)
	}
	rt.sqlRunner.Store(s)
	return s
}

func seedSQLOf(t *testing.T, db *store.DB, token, name, stmt string, writes bool) store.DatabaseSQLSchedule {
	t.Helper()
	s, err := db.CreateDatabaseSQLSchedule(context.Background(), store.DatabaseSQLSchedule{DatabaseName: "main", Name: name,
		PrincipalType: store.PrincipalTypeToken, PrincipalID: token, SQL: stmt, Writes: writes, Cron: "0 3 * * *", Timezone: "UTC"}, 20)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestSQLScheduleUpdate(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	cookie := loginTestSession(t, rt, db)
	seedMatrixToken(t, db, "root", []string{AbilityRoot})
	s := seedSQLOf(t, db, "root", "a", "delete from t", true)
	for _, tc := range []struct {
		body, text string
		want       int
	}{
		{`{"sql":"drop table t"}`, "new statement", http.StatusBadRequest},
		{`{"name":"b","writes":false}`, "new statement", http.StatusBadRequest},
		{`{"principal_id":"other"}`, "new statement", http.StatusBadRequest},
		{`{}`, "at least one", http.StatusBadRequest},
		{`{"name":" "}`, "name must be", http.StatusBadRequest},
		{`{"cron":"0 0 31 2 *"}`, "never runs", http.StatusBadRequest},
		{`{"timezone":"Mars/Base"}`, "timezone", http.StatusBadRequest},
		{`{"name":"b","cron":"0 4 * * *","timezone":"Europe/Berlin"}`, `"timezone":"Europe/Berlin"`, http.StatusOK},
	} {
		rec := viewerDo(t, rt, cookie, http.MethodPatch, sqlSchedulesPath+"/"+s.ID, tc.body)
		if rec.Code != tc.want || !strings.Contains(rec.Body.String(), tc.text) {
			t.Errorf("%s = %d %s, want %d with %q", tc.body, rec.Code, rec.Body, tc.want, tc.text)
		}
	}
	got, err := db.GetDatabaseSQLSchedule(context.Background(), "main", s.ID)
	if err != nil || got.Name != "b" || got.Cron != "0 4 * * *" || got.SQL != "delete from t" || !got.Writes || got.PrincipalID != "root" {
		t.Errorf("stored = %+v, %v", got, err)
	}
}

func TestSQLScheduleRunNow(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	seedMatrixToken(t, db, "root", []string{AbilityRoot})
	s := seedSQLOf(t, db, "root", "a", "delete from t", true)
	path := sqlSchedulesPath + "/" + s.ID + "/run"
	run := func(body string, want int, text string) string {
		t.Helper()
		rec := viewerDo(t, rt, cookie, http.MethodPost, path, body)
		if rec.Code != want || !strings.Contains(rec.Body.String(), text) {
			t.Fatalf("run %s = %d %s, want %d with %q", body, rec.Code, rec.Body, want, text)
		}
		return rec.Body.String()
	}
	run(`{"confirm":"main"}`, http.StatusServiceUnavailable, "not running yet")
	sched := startSQLRunner(rt)
	run("", http.StatusBadRequest, "confirm")
	run(`{"confirm":"other"}`, http.StatusBadRequest, "confirm")
	if fake.calls != 0 {
		t.Fatalf("a refused run was sent %d times", fake.calls)
	}

	var started sqlRunResource
	if err := json.Unmarshal([]byte(run(`{"confirm":"main"}`, http.StatusAccepted, `"running"`)), &started); err != nil {
		t.Fatal(err)
	}
	sched.wg.Wait()
	after, err := db.GetDatabaseSQLSchedule(ctx, "main", s.ID)
	runs, rerr := db.ListDatabaseSQLRuns(ctx, s.ID, 5)
	if err != nil || rerr != nil || len(runs) != 1 || runs[0].ID != started.ID || runs[0].Status != store.SQLRunSucceeded || !after.LastDue.Equal(s.LastDue) || fake.calls != 1 {
		t.Fatalf("runs = %+v, schedule = %+v, sent %d, %v %v", runs, after, fake.calls, err, rerr)
	}

	// An unclear change pauses the schedule, and running it again needs a resume first.
	fake.fail = &docker.ExecExitError{ExitCode: 137}
	run(`{"confirm":"main"}`, http.StatusAccepted, `"running"`)
	sched.wg.Wait()
	run(`{"confirm":"main"}`, http.StatusConflict, "check the data")
	if fake.calls != 2 {
		t.Errorf("statements sent = %d, want 2", fake.calls)
	}
}

// A run asked for by a person belongs to the scheduler, so the next check must not close it as abandoned.
func TestSQLScheduleRunNow_SharesLimitAndOwnership(t *testing.T) {
	rt, db, _ := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	seedMatrixToken(t, db, "root", []string{AbilityRoot})
	s := seedSQLOf(t, db, "root", "a", "select 1", false)
	sched := startSQLRunner(rt)
	limits := rt.runtimeSettings.SQLScheduleLimits(ctx)
	sched.running.Store(int64(limits.MaxConcurrent))
	if rec := viewerDo(t, rt, cookie, http.MethodPost, sqlSchedulesPath+"/"+s.ID+"/run", ""); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "nothing was started") {
		t.Fatalf("over the limit = %d %s", rec.Code, rec.Body)
	}
	sched.running.Store(0)
	// The run stays unfinished: only the claim and the ownership matter here.
	sched.launch = func(_ store.DatabaseSQLSchedule, run store.DatabaseSQLRun, _ sqlRunBy, _ runtimesettings.SQLScheduleLimits) {
		sched.mu.Lock()
		sched.active[run.ID] = struct{}{}
		sched.mu.Unlock()
	}
	gone, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := sched.runNow(gone, s, sqlScheduleCreator(s)); !errors.Is(err, context.Canceled) {
		t.Fatalf("run for a caller that left = %v", err)
	}
	run, err := sched.runNow(ctx, s, sqlScheduleCreator(s))
	if err != nil {
		t.Fatal(err)
	}
	if err := sched.tick(ctx, run.StartedAt); err != nil {
		t.Fatal(err)
	}
	if runs, err := db.ListDatabaseSQLRuns(ctx, s.ID, 5); err != nil || len(runs) != 1 || runs[0].Status != store.SQLRunRunning {
		t.Errorf("runs after a check = %+v, %v", runs, err)
	}
}

func TestSQLScheduleActions_Callers(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	ctx := context.Background()
	bootstrapTestAdmin(t, db)
	startSQLRunner(rt)
	reader := seedMatrixToken(t, db, "reader", []string{AbilityReadSensitive})
	other := seedMatrixToken(t, db, "other", []string{AbilityReadSensitive})
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("sql-run-agent"), Abilities: []string{AbilityRoot}, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}
	read := seedSQLOf(t, db, "reader", "read", "select 1", false)
	// The creator lost write access after the schedule was made.
	write := seedSQLOf(t, db, "reader", "write", "delete from t", true)
	for _, tc := range []struct {
		name, bearer, id string
		want             int
	}{
		{"another member", other, read.ID, http.StatusNotFound},
		{"agent", "sql-run-agent", read.ID, http.StatusForbidden},
		{"creator without write access", reader, write.ID, http.StatusForbidden},
	} {
		if code := matrixDo(rt, http.MethodPost, sqlSchedulesPath+"/"+tc.id+"/run", bearer(tc.bearer)); code != tc.want {
			t.Errorf("run by %s = %d, want %d", tc.name, code, tc.want)
		}
		if code := matrixDo(rt, http.MethodPatch, sqlSchedulesPath+"/"+tc.id, bearer(tc.bearer)); code != tc.want {
			t.Errorf("edit by %s = %d, want %d", tc.name, code, tc.want)
		}
	}
	if fake.calls != 0 {
		t.Errorf("a refused run was sent %d times", fake.calls)
	}
}

func TestSQLScheduleRunNow_AuditNamesWhoStartedIt(t *testing.T) {
	rt, db, _, w := auditedRouter(t, false)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	seedMatrixToken(t, db, "alice", []string{AbilityRoot})
	s := seedSQLOf(t, db, "alice", "a", "delete from t", true)
	sched := startSQLRunner(rt)
	if rec := viewerDo(t, rt, cookie, http.MethodPost, sqlSchedulesPath+"/"+s.ID+"/run", `{"confirm":"main"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("run = %d %s", rec.Code, rec.Body)
	}
	sched.wg.Wait()
	w.Flush(ctx)
	entries, err := db.ListAuditEntries(ctx, 50, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	found := 0
	for _, e := range entries {
		if strings.Contains(e.Path, s.ID+"/run#") && e.ClientKind == "system" {
			found++
			if e.ActorType != "session" || e.ActorID == "alice" || e.ActorID == "" {
				t.Errorf("audit entry of the run = %+v", e)
			}
		}
	}
	if found != 1 {
		t.Errorf("audit entries of the run = %d, want 1", found)
	}
	statements, _, err := db.ListDatabaseStatementAudits(ctx, store.DatabaseStatementAuditFilter{DatabaseName: "main", Limit: 50})
	if err != nil || len(statements) == 0 {
		t.Fatalf("statement audit = %+v, %v", statements, err)
	}
	for _, e := range statements {
		if e.PrincipalID == "alice" || e.PrincipalType != store.PrincipalTypeUser {
			t.Errorf("statement audit = %+v", e)
		}
	}
}
