package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbparams"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseSessionsRefusesEnginesWithoutSessions(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatal(err)
	}
	rec := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/cache/sessions", "")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "Postgres, MySQL and MariaDB only") {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestDatabaseSessionActionNeedsStartTime(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	for path, body := range map[string]string{
		"/api/v1/databases/pg/sessions/10/end":     `{}`,
		"/api/v1/databases/pg/sessions/abc/cancel": `{}`,
		"/api/v1/databases/pg/sessions/10/cancel":  `{"started":"2026-12-24T10:00:00+00:00"}`,
	} {
		if rec := viewerDo(t, rt, cookie, http.MethodPost, path, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d", path, rec.Code)
		}
	}
}

func TestDatabaseSessionTimeoutsBoundToShownValues(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/databases/pg/sessions/timeouts"
	post := func(body string) int { return viewerDo(t, rt, cookie, http.MethodPost, path, body).Code }
	if code := post(`{"set":{"statement_timeout":"60000"},"expected":{"statement_timeout":"5"},"confirm":true}`); code != http.StatusConflict {
		t.Fatalf("stale old value = %d", code)
	}
	if code := post(`{"set":{"work_mem":"8MB"},"expected":{"work_mem":""},"confirm":true}`); code != http.StatusBadRequest {
		t.Fatalf("other parameter = %d", code)
	}
	if code := post(`{"set":{"statement_timeout":"60000"},"expected":{"statement_timeout":""}}`); code != http.StatusBadRequest {
		t.Fatalf("no confirm = %d", code)
	}
	if code := post(`{"set":{"statement_timeout":"60000"},"expected":{"statement_timeout":""},"confirm":true}`); code != http.StatusOK {
		t.Fatalf("apply = %d", code)
	}
	p, err := db.GetDatabaseEngineParams(ctx, "pg")
	if err != nil || p.Applied["statement_timeout"] != "60000" || p.PendingRaw != nil {
		t.Fatalf("params = %+v err = %v", p, err)
	}
	if code := post(`{"set":{"statement_timeout":""},"expected":{"statement_timeout":"60000"},"confirm":true}`); code != http.StatusOK {
		t.Fatalf("undo = %d", code)
	}
}

func TestDatabaseSessionActionNeverReturnsStatementText(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	viewerOverviews.invalidate("main")
	cookie := loginTestSession(t, rt, db)
	fake.out = `{"max":100,"used":1,"login":"app","sees_all":true,"can_signal":true}` + "\n" +
		`{"pid":10,"started":"2026-12-24T10:00:00+00:00","user":"app","state":"active","query":"SELECT salary FROM staff","query_start":"2026-12-24T10:05:00+00:00","blocked_by":[],"protected":""}` + "\n"
	list := viewerDo(t, rt, cookie, http.MethodGet, "/api/v1/databases/main/sessions", "")
	if list.Code != http.StatusOK || !strings.Contains(list.Body.String(), "salary") {
		t.Fatalf("list = %d %s", list.Code, list.Body.String())
	}
	for _, action := range []string{"cancel", "end"} {
		rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/main/sessions/10/"+action,
			`{"started":"2026-12-24T10:00:00+00:00","statement_id":"2026-12-24T10:05:00+00:00","dry_run":true}`)
		if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "salary") {
			t.Errorf("%s dry run = %d %s", action, rec.Code, rec.Body.String())
		}
	}
}

func TestDatabaseSessionsNameAppsWhenConnectionsAreExhausted(t *testing.T) {
	rt, db, fake := newViewerTestRouter(t, store.EnginePostgres)
	viewerOverviews.invalidate("main")
	bootstrapTestAdmin(t, db)
	for _, app := range []string{"shop", "hidden"} {
		svc := store.DesiredService{Name: app, Image: "img:1", Port: 80, DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "main", Field: "url"}}}
		if err := db.SaveDesiredService(context.Background(), svc); err != nil {
			t.Fatal(err)
		}
	}
	user := storeUserWithAbilitiesForTest(t, db, "ops@example.com", []string{AbilityRoot})
	attachTestPolicy(t, db, "deny-hidden", "Deny", "*", "app:hidden", store.PrincipalTypeUser, user.ID)
	fake.fail = &docker.ExecExitError{ExitCode: 2, Stderr: "psql: error: FATAL:  sorry, too many clients already"}
	rec := viewerDo(t, rt, sessionCookieForTest(t, rt, user.ID), http.MethodGet, "/api/v1/databases/main/sessions/diagnosis", "")
	body := rec.Body.String()
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(body, `"code":"connections_exhausted"`) || !strings.Contains(body, `"apps":["shop"]`) || strings.Contains(body, "hidden") {
		t.Fatalf("status = %d body = %s", rec.Code, body)
	}
}

type applyFails struct{ *store.DB }

func (applyFails) ApplyDatabaseEngineParams(context.Context, string, string) (bool, error) {
	return false, errors.New("disk full")
}

func TestDatabaseSessionTimeoutsLeaveNothingStagedWhenApplyFails(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	rt.databases = applyFails{db}
	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/pg/sessions/timeouts",
		`{"set":{"idle_in_transaction_session_timeout":"300000"},"expected":{"idle_in_transaction_session_timeout":""},"confirm":true}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if p, err := db.GetDatabaseEngineParams(ctx, "pg"); err != nil || p.PendingRaw != nil {
		t.Fatalf("a set is still staged: %+v %v", p, err)
	}
}

func TestSessionTimeoutSuggestions(t *testing.T) {
	rt, _ := newTestRouter(t)
	for engine, want := range map[string]string{
		store.EnginePostgres: "idle_in_transaction_session_timeout",
		store.EngineMySQL:    "innodb_lock_wait_timeout",
		store.EngineMariaDB:  "innodb_lock_wait_timeout",
	} {
		var byDefault []string
		for _, s := range rt.sessionTimeoutSuggestions(context.Background(), engine) {
			if _, err := dbparams.ValidateOne(engine, s.Name, s.Suggested, dbparams.Limits{}); err != nil {
				t.Errorf("%s: %v", engine, err)
			}
			if !s.Optional {
				byDefault = append(byDefault, s.Name)
			} else if s.Note == "" {
				t.Errorf("%s: %s does not say what it cancels", engine, s.Name)
			}
		}
		if len(byDefault) != 1 || byDefault[0] != want {
			t.Errorf("%s: suggested by default %v, want %s", engine, byDefault, want)
		}
	}
}

// Both ways to apply parameters follow the same rule, and neither changes what is staged or running.
func TestDatabaseParamsApplyRefusedWhenProtectedOrLocked(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	saveProtectedDatabase(t, db)
	if err := db.StageDatabaseEngineParams(ctx, "pg", map[string]string{"work_mem": "8MB"}, "a", nil); err != nil {
		t.Fatal(err)
	}
	apply := func() int {
		return viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/pg/params/apply", `{"confirm":true}`).Code
	}
	if code := apply(); code != http.StatusConflict {
		t.Fatalf("protected = %d", code)
	}
	if err := db.SetDatabaseEnvironment(ctx, "pg", ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEmergencyLock(ctx, "root", "incident", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code := apply(); code != http.StatusLocked {
		t.Fatalf("locked = %d", code)
	}
	if p, err := db.GetDatabaseEngineParams(ctx, "pg"); err != nil || p.PendingRaw == nil || len(p.Applied) != 0 {
		t.Fatalf("params = %+v err = %v", p, err)
	}
	if _, err := db.ClearEmergencyLock(ctx, "root", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code := apply(); code != http.StatusOK {
		t.Fatalf("free = %d", code)
	}
}

// A deliberate start applies a staged set, also in a protected environment, but never under an emergency lock.
func TestStagedParamsStayStagedUnderEmergencyLock(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	saveProtectedDatabase(t, db)
	if err := db.StageDatabaseEngineParams(ctx, "pg", map[string]string{"work_mem": "8MB"}, "a", nil); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEmergencyLock(ctx, "root", "incident", time.Now()); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(http.MethodPost, "/api/v1/databases/pg/start", nil)
	if rt.applyStagedDatabaseParams(r, "pg") {
		t.Fatal("applied under an emergency lock")
	}
	if p, err := db.GetDatabaseEngineParams(ctx, "pg"); err != nil || p.PendingRaw == nil || len(p.Applied) != 0 {
		t.Fatalf("params = %+v err = %v", p, err)
	}
	if _, err := db.ClearEmergencyLock(ctx, "root", time.Now()); err != nil {
		t.Fatal(err)
	}
	if !rt.applyStagedDatabaseParams(r, "pg") {
		t.Fatal("not applied after the lock was lifted")
	}
}

func TestDatabaseSessionTimeoutsRefusedInProtectedEnvironment(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	saveProtectedDatabase(t, db)
	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/databases/pg/sessions/timeouts", `{"set":{"statement_timeout":"60000"},"expected":{"statement_timeout":""},"confirm":true}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if p, err := db.GetDatabaseEngineParams(ctx, "pg"); err != nil || p.PendingRaw != nil || len(p.Applied) != 0 {
		t.Fatalf("something was saved: %+v %v", p, err)
	}
}

// saveProtectedDatabase saves database pg inside a protected environment.
func saveProtectedDatabase(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveProject(ctx, store.Project{ID: "proj1", Name: "proj1", CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env1", ProjectID: "proj1", Name: "prod", Protected: true, Kind: store.EnvironmentKindProduction, Scope: store.EnvironmentScopeProject, CreatedAt: "2026-10-01T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDatabaseEnvironment(ctx, "pg", "env1"); err != nil {
		t.Fatal(err)
	}
}
