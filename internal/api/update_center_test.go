package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/dbupgrade"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

func getUpdateCenter(t *testing.T, rt *Router, req *http.Request) (updateCenterResource, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var out updateCenterResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out, rec.Body.String()
}

func updateClassByName(t *testing.T, res updateCenterResource, name string) updateCenterClass {
	t.Helper()
	for _, c := range res.Classes {
		if c.Class == name {
			return c
		}
	}
	t.Fatalf("class %q missing", name)
	return updateCenterClass{}
}

func TestUpdateCenterScopedCaller(t *testing.T) {
	t.Parallel()
	f := newTeamFixture(t)
	rt, db, ctx := f.rt, f.db, context.Background()
	cat, err := dbupgrade.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	rt.SetDatabaseUpgrader(&dbupgrade.Manager{Store: db, Advisor: dbupgrade.Advisor{Catalog: cat, EOLWarn: dbupgrade.DefaultEOLWarn}, Runner: &dbupgrade.Runner{Store: db, Catalog: cat}})
	for _, app := range []string{appA, appB} {
		if err := db.RecordImageAutoUpdateCheck(ctx, app, imageUpdateAvailable, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	u, err := rt.createLocalUserInTeam(ctx, "dev@instance.test", "", teamMatrixPassword, []string{AbilityRead}, store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	res, body := getUpdateCenter(t, rt, authedRequest(t, sessionCookieForTest(t, rt, u.ID), http.MethodGet, "/api/v1/update-center", ""))
	for _, leak := range []string{appA, appB, dbA, dbB} {
		if strings.Contains(body, leak) {
			t.Errorf("default team member sees %q: %s", leak, body)
		}
	}
	for _, class := range []string{updateClassAgents, updateClassOS} {
		if c := updateClassByName(t, res, class); c.Status != updateStatusNoAccess {
			t.Errorf("%s status = %q, want no_access", class, c.Status)
		}
	}

	member, body := getUpdateCenter(t, rt, authedRequest(t, f.cookies[store.TeamRoleDeveloper], http.MethodGet, "/api/v1/update-center", ""))
	if c := updateClassByName(t, member, updateClassPlatform); c.Status != updateStatusNoAccess {
		t.Errorf("tenant platform = %q, want no_access", c.Status)
	}
	if c := updateClassByName(t, member, updateClassImages); c.Pending != 1 || !strings.Contains(body, appA) || strings.Contains(body, appB) {
		t.Errorf("team A member images = %+v", c)
	}
	for class, source := range map[string]string{updateClassDatabases: "/api/v1/databases/upgrade-summary", updateClassTemplates: "/api/v1/template-upgrades"} {
		if c := updateClassByName(t, member, class); c.Status != updateStatusNoAccess || len(c.Items) != 0 {
			t.Errorf("tenant %s = %+v, want no_access", class, c)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookies[store.TeamRoleDeveloper], http.MethodGet, source, ""))
		if rec.Code != http.StatusForbidden {
			t.Errorf("tenant %s source status = %d, want 403", class, rec.Code)
		}
	}
	if strings.Contains(body, dbA) || strings.Contains(body, dbB) {
		t.Errorf("tenant sees databases: %s", body)
	}
}

// Not parallel: it overrides the build version.
func TestUpdateCenterPlatformReleaseAge(t *testing.T) {
	old := version.Version
	version.Version = "v9.0.0"
	t.Cleanup(func() { version.Version = old })
	rt, _ := newTestRouter(t)
	check := func(name, want string, wantTime bool) {
		t.Helper()
		c := newUpdateClass(updateClassPlatform, "/settings/updates")
		if err := rt.updateCenterPlatform(httptest.NewRequest(http.MethodGet, "/api/v1/update-center", nil), &c); err != nil {
			t.Fatal(err)
		}
		c.finish()
		if c.Status != want || (c.CheckedAt != nil) != wantTime {
			t.Errorf("%s: status = %q, checked_at = %v, want %q and time %v", name, c.Status, c.CheckedAt, want, wantTime)
		}
	}
	rt.updatesCache.set(&githubRelease{TagName: "v9.0.0"})
	check("fresh", updateStatusUpToDate, true)
	rt.updatesCache.fetchedAt = rt.updatesCache.fetchedAt.Add(-2 * updatesCacheTTL)
	check("old", updateStatusUnknown, true)
	rt.updatesCache.set(&githubRelease{TagName: "v9.0.0"})
	rt.expireReleaseCaches()
	check("expired", updateStatusUnknown, false)
}

func TestUpdateCenterAgentAndRoot(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for name, env := range map[string]string{"devapp": "env_dev", "prodapp": "env_production"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "img:v1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := db.SetServiceEnvironment(ctx, name, env); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.RecordImageAutoUpdateCheck(ctx, "prodapp", imageUpdateAvailable, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateAIControlSettings(ctx, "operate", []string{"dev", "production", "custom"}, "test"); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)

	root, _ := getUpdateCenter(t, rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/update-center", ""))
	if c := updateClassByName(t, root, updateClassImages); c.Status != updateStatusPending || c.Unknown != 1 || c.CheckedAt == nil {
		t.Errorf("root images = %+v, want 1 pending and 1 never checked", c)
	}
	if c := updateClassByName(t, root, updateClassPlatform); c.Status != updateStatusUnknown {
		t.Errorf("platform with nothing cached = %q, want unknown", c.Status)
	}
	if c := updateClassByName(t, root, updateClassOS); c.Status != updateStatusUnknown {
		t.Errorf("os without a reading = %q, want unknown", c.Status)
	}

	token := createTestAgent(t, rt, cookie).Token
	agent, body := getUpdateCenter(t, rt, bearerRequest(http.MethodGet, "/api/v1/update-center", "", token))
	if strings.Contains(body, "prodapp") {
		t.Errorf("agent sees a production app: %s", body)
	}
	for _, class := range []string{updateClassAgents, updateClassOS} {
		if c := updateClassByName(t, agent, class); c.Status != updateStatusNoAccess {
			t.Errorf("agent %s status = %q, want no_access", class, c.Status)
		}
	}
}

func TestUpdateCenterApplyAndBackup(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordImageAutoUpdateCheck(ctx, "web", imageUpdateAvailable, time.Now()); err != nil {
		t.Fatal(err)
	}
	root, _ := getUpdateCenter(t, rt, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/update-center", ""))
	reader, err := rt.createLocalUserInTeam(ctx, "reader@instance.test", "", teamMatrixPassword, []string{AbilityRead}, store.DefaultTeamID, store.TeamRoleDeveloper)
	if err != nil {
		t.Fatal(err)
	}
	read, _ := getUpdateCenter(t, rt, authedRequest(t, sessionCookieForTest(t, rt, reader.ID), http.MethodGet, "/api/v1/update-center", ""))
	for who, tc := range map[string]struct {
		res  updateCenterResource
		want bool
	}{"root": {root, true}, "reader": {read, false}} {
		items := updateClassByName(t, tc.res, updateClassImages).Items
		if len(items) != 1 || items[0].CanApply != tc.want || items[0].Backup.State != backupStateNoData {
			t.Errorf("%s images = %+v", who, items)
		}
	}
}

func TestLatestSuccess(t *testing.T) {
	t.Parallel()
	got := latestSuccess([]store.BackupHistory{
		{Status: store.BackupStatusSucceeded, FinishedAt: "2026-01-01T00:00:00Z"},
		{Status: "failed", FinishedAt: "2026-03-01T00:00:00Z"},
		{Status: store.BackupStatusSucceeded, FinishedAt: "2026-02-01T00:00:00Z"},
	})
	if got == nil || got.Month() != time.February {
		t.Errorf("latestSuccess = %v", got)
	}
}

func TestDecideDatabaseUpdate(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 1, 10, 0, 0, 0, 0, time.UTC)
	fresh, old := now.Add(-time.Hour), now.Add(-72*time.Hour)
	patch := dbupgrade.Target{Version: "16.11", Kind: dbupgrade.KindPatch, Automatic: true}
	cat, err := dbupgrade.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	advise := func(engine, version string) func(*databaseUpdateInput) {
		return func(in *databaseUpdateInput) {
			in.overview.Advice = dbupgrade.Advisor{Catalog: cat}.Advise(engine, version, now)
			// Security has its own rule; these rows are about the engine and the tag.
			for i := range in.overview.Advice.Targets {
				in.overview.Advice.Targets[i].Security = false
			}
		}
	}
	major := dbupgrade.Target{Version: "18.1", Kind: dbupgrade.KindMajor}
	base := func() databaseUpdateInput {
		return databaseUpdateInput{overview: dbupgrade.Overview{Advice: dbupgrade.Advice{Targets: []dbupgrade.Target{patch, major}}},
			mayApply: true, backupAt: &fresh, backupFresh: 26 * time.Hour, now: now}
	}
	for name, tc := range map[string]struct {
		edit           func(*databaseUpdateInput)
		canApply, bulk bool
		skip           string
	}{
		"patch":      {func(*databaseUpdateInput) {}, true, true, ""},
		"old copy":   {func(in *databaseUpdateInput) { in.backupAt = &old }, true, false, "no successful backup"},
		"no copy":    {func(in *databaseUpdateInput) { in.backupAt = nil }, true, false, "no successful backup"},
		"urgent":     {func(in *databaseUpdateInput) { in.urgent = true }, true, false, "security or end of life"},
		"blocked":    {func(in *databaseUpdateInput) { in.overview.Blockers = []string{"the database is stopped"} }, false, false, "stopped"},
		"no access":  {func(in *databaseUpdateInput) { in.mayApply = false }, false, false, "your access"},
		"params":     {func(in *databaseUpdateInput) { in.badParams = []string{"work_mem"} }, false, false, "work_mem"},
		"mysql":      {advise("mysql", "8.0.40"), true, false, "MySQL upgrades its data dictionary"},
		"floating":   {advise("postgres", "16"), true, false, "the tag floats"},
		"major only": {func(in *databaseUpdateInput) { in.overview.Advice.Targets = []dbupgrade.Target{major} }, false, false, "major"},
	} {
		in := base()
		tc.edit(&in)
		got := decideDatabaseUpdate(in)
		if got.canApply != tc.canApply || got.bulk != tc.bulk || !strings.Contains(got.skip, tc.skip) || got.target == major.Version ||
			(got.lowRisk && (name == "mysql" || name == "floating")) {
			t.Errorf("%s = %+v", name, got)
		}
	}
}

func TestUpdateCenterDatabaseCanApply(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cat, err := dbupgrade.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	rt.SetDatabaseUpgrader(&dbupgrade.Manager{Store: db, Advisor: dbupgrade.Advisor{Catalog: cat, EOLWarn: dbupgrade.DefaultEOLWarn}, Runner: &dbupgrade.Runner{Store: db, Catalog: cat}})
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "pg", Engine: "postgres", Version: "16.10"}); err != nil {
		t.Fatal(err)
	}
	root, _ := getUpdateCenter(t, rt, authedRequest(t, loginTestSession(t, rt, db), http.MethodGet, "/api/v1/update-center", ""))
	items := updateClassByName(t, root, updateClassDatabases).Items
	if len(items) != 1 || items[0].Target != "16.11" || items[0].CanApply || items[0].Bulk || !strings.Contains(items[0].Skip, "backup target") {
		t.Fatalf("databases = %+v", items)
	}
}
