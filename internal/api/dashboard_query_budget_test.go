package api

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// dashboardAppsListStatements caps the statements GET /api/v1/apps may run with 50 apps.
// A constant ceiling means a per-row lookup (50 extra statements) fails this test.
const dashboardAppsListStatements = 40

var dashQueriesRe = regexp.MustCompile(`queries;desc="(\d+)"`)

// dashboardStatements seeds 50 apps in 5 projects and returns the statements each hot dashboard read ran.
func dashboardStatements(t *testing.T, apps int, paths []string) map[string]int64 {
	t.Helper()
	db := openTestDB(t)
	adb := newTestAlertingDB(t)
	logger := slog.New(slog.NewTextHandler(discardWriter{}, nil))
	rt := NewRouter(logger, testBrand(), db, WithAlertRules(adb), WithNotificationChannels(adb), WithAlertNoise(adb), WithInbox(adb))
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	t.Cleanup(func() { store.SetStatementTiming(store.StatementTimingConfig{Enabled: false}) })
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for p := 0; p < 5; p++ {
		pid := fmt.Sprintf("proj-%d", p)
		must(db.SaveProject(ctx, store.Project{ID: pid, Name: pid, CreatedAt: "2026-10-01T00:00:00Z"}))
		must(db.SaveEnvironment(ctx, store.Environment{ID: "env-" + pid, ProjectID: pid, Name: "prod", CreatedAt: "2026-10-01T00:00:00Z"}))
	}
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	for i := 0; i < apps; i++ {
		name := fmt.Sprintf("app-%02d", i)
		pid := fmt.Sprintf("proj-%d", i%5)
		must(db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", Port: 80}))
		must(db.UpdateServiceProject(ctx, name, pid))
		must(db.SetServiceEnvironment(ctx, name, "env-"+pid))
		must(db.SaveDeployAttempt(ctx, store.DeployAttempt{
			ID: fmt.Sprintf("dep_%03d", i), ServiceName: name, Image: "nginx:1",
			Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusSucceeded,
			StartedAt: base.Add(time.Duration(i) * time.Second), Branch: "main",
		}))
	}
	for i := 0; i < 10; i++ {
		must(db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: fmt.Sprintf("db-%02d", i), Engine: store.EnginePostgres, Version: "16"}))
	}
	if rec := rsDo(t, rt, cookie, http.MethodPut, rsBase+"/"+runtimesettings.KeyPerfStatementTiming, `{"value":true}`); rec.Code != http.StatusOK {
		t.Fatalf("enable timing = %d", rec.Code)
	}
	out := map[string]int64{}
	for _, p := range paths {
		var n int64
		// The second call is the steady cost, after process caches warm.
		for range 2 {
			req := httptest.NewRequest(http.MethodGet, p, nil)
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				// Routes whose backing service is not wired in this fixture report -1.
				t.Logf("GET %s = %d, not measured", p, rec.Code)
				n = -1
				break
			}
			m := dashQueriesRe.FindStringSubmatch(rec.Header().Get(headerServerTiming))
			if m == nil {
				t.Fatalf("GET %s: no query count in %q", p, rec.Header().Get(headerServerTiming))
			}
			n, _ = strconv.ParseInt(m[1], 10, 64)
		}
		out[p] = n
	}
	return out
}

// Audit of the hot dashboard reads: logs statements per request with 50 apps seeded.
func TestDashboardReadStatementAudit(t *testing.T) {
	paths := []string{
		"/api/v1/apps", "/api/v1/apps/app-01", "/api/v1/apps-summary", "/api/v1/projects",
		"/api/v1/projects/proj-0/topology", "/api/v1/databases", "/api/v1/nodes",
		"/api/v1/deployments", "/api/v1/inbox", "/api/v1/alert-history", "/api/v1/shell/live",
	}
	few := dashboardStatements(t, 5, paths)
	got := dashboardStatements(t, 50, paths)
	for _, p := range paths {
		t.Logf("AUDIT %-40s 5 apps %3d  50 apps %3d", p, few[p], got[p])
	}
}

// Listing apps runs a constant number of statements, not one per app.
func TestAppsListStatementsDoNotScaleWithApps(t *testing.T) {
	got := dashboardStatements(t, 50, []string{"/api/v1/apps"})["/api/v1/apps"]
	if got > dashboardAppsListStatements {
		t.Fatalf("GET /api/v1/apps ran %d statements with 50 apps, want at most %d", got, dashboardAppsListStatements)
	}
}
