package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestHandleStopProject_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_nope/stop", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

func TestHandleStartProject_NotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_nope/start", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusNotFound, rec.Body.String())
	}
}

// TestHandleStopProject_SuspendsEveryAppAndDatabase and its start-side
// counterpart exercise the real store end to end: every app and database
// filed under the project gets suspended/resumed, nothing outside the
// project is touched.
func TestHandleStopProject_SuspendsEveryAppAndDatabase(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "demo"}); err != nil {
		t.Fatalf("SaveProject() error = %v", err)
	}
	seedStopProjectFixtures(ctx, t, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/stop", ""))
	got := decodeProjectLifecycleResponse(t, rec)
	if len(got.SucceededApps) != 2 || got.SucceededApps[0] != "api" || got.SucceededApps[1] != "web" {
		t.Fatalf("SucceededApps = %v, want [api web]", got.SucceededApps)
	}
	if len(got.SucceededDatabases) != 1 || got.SucceededDatabases[0] != "main" {
		t.Fatalf("SucceededDatabases = %v, want [main]", got.SucceededDatabases)
	}
	if len(got.FailedApps) != 0 || len(got.FailedDatabases) != 0 {
		t.Fatalf("FailedApps/FailedDatabases = %v/%v, want none", got.FailedApps, got.FailedDatabases)
	}

	webSvc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService(web) error = %v", err)
	}
	if !webSvc.Suspended {
		t.Error("web.Suspended = false, want true")
	}
	otherSvc, err := db.GetDesiredService(ctx, "other")
	if err != nil {
		t.Fatalf("GetDesiredService(other) error = %v", err)
	}
	if otherSvc.Suspended {
		t.Error("other.Suspended = true, want false (not in this project)")
	}
	mainDB, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase(main) error = %v", err)
	}
	if !mainDB.Suspended {
		t.Error("main.Suspended = false, want true")
	}
}

func TestHandleStartProject_ResumesEveryAppAndDatabase(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()

	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "demo"}); err != nil {
		t.Fatalf("SaveProject() error = %v", err)
	}
	seedStopProjectFixtures(ctx, t, db)
	if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
		t.Fatalf("seed suspend web: %v", err)
	}
	if err := db.UpdateServiceSuspended(ctx, "api", true); err != nil {
		t.Fatalf("seed suspend api: %v", err)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "main", true); err != nil {
		t.Fatalf("seed suspend main: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/start", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	webSvc, err := db.GetDesiredService(ctx, "web")
	if err != nil {
		t.Fatalf("GetDesiredService(web) error = %v", err)
	}
	if webSvc.Suspended {
		t.Error("web.Suspended = true, want false")
	}
	mainDB, err := db.GetDesiredDatabase(ctx, "main")
	if err != nil {
		t.Fatalf("GetDesiredDatabase(main) error = %v", err)
	}
	if mainDB.Suspended {
		t.Error("main.Suspended = true, want false")
	}
}

func TestProjectLifecycle_Authorization(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	for _, id := range []string{"proj_1", "proj_apps"} {
		if err := db.SaveProject(ctx, store.Project{ID: id, Name: id}); err != nil {
			t.Fatal(err)
		}
	}
	seedStopProjectFixtures(ctx, t, db)
	if err := db.UpdateServiceProject(ctx, "other", "proj_apps"); err != nil {
		t.Fatal(err)
	}
	deployer := storeUserWithAbilitiesForTest(t, db, "deploy@example.com", []string{AbilityDeploy})
	denied := storeUserWithAbilitiesForTest(t, db, "denied@example.com", []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive})
	attachTestPolicy(t, db, "deny-main", "Deny", AbilityWriteSensitive, "database:main", store.PrincipalTypeUser, denied.ID)
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "agent", Name: "agent", TokenHash: hashToken("lifecycle-agent"), Abilities: []string{AbilityRead, AbilityDeploy, AbilityWriteSensitive}, OwnerUserID: denied.ID, AgentName: "bot"}); err != nil {
		t.Fatal(err)
	}

	refused := func(name string, req *http.Request) string {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("%s: status = %d, body = %s", name, rec.Code, rec.Body.String())
		}
		web, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		main, err := db.GetDesiredDatabase(ctx, "main")
		if err != nil {
			t.Fatal(err)
		}
		if web.Suspended || main.Suspended {
			t.Fatalf("%s: a refused stop changed state", name)
		}
		return rec.Body.String()
	}
	as := func(userID, path string) *http.Request {
		return authedRequest(t, sessionCookieForTest(t, rt, userID), http.MethodPost, path, "")
	}

	body := refused("deploy only", as(deployer.ID, "/api/v1/projects/proj_1/stop"))
	if !strings.Contains(body, "this project has 1 databases; stopping or starting them needs write:sensitive") || strings.Contains(body, `"main"`) {
		t.Fatalf("deploy only body = %s", body)
	}
	refused("deny rule", as(denied.ID, "/api/v1/projects/proj_1/stop"))
	agentReq := httptest.NewRequest(http.MethodPost, "/api/v1/projects/proj_1/stop", nil)
	agentReq.Header.Set("Authorization", "Bearer lifecycle-agent")
	refused("agent", agentReq)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, as(deployer.ID, "/api/v1/projects/proj_apps/stop"))
	if got := decodeProjectLifecycleResponse(t, rec); len(got.SucceededApps) != 1 {
		t.Fatalf("apps only = %+v", got)
	}
}

// decodeProjectLifecycleResponse asserts rec is a 200 OK and decodes its
// JSON body into a projectLifecycleResult.
func decodeProjectLifecycleResponse(t *testing.T, rec *httptest.ResponseRecorder) projectLifecycleResult {
	t.Helper()
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got projectLifecycleResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return got
}

// seedStopProjectFixtures saves two apps and one database under proj_1
// plus one app left project-less, so tests can assert the project scope
// is respected, not just that suspend/resume works at all.
func seedStopProjectFixtures(ctx context.Context, t *testing.T, db *store.DB) {
	t.Helper()
	for _, svc := range []store.DesiredService{
		{Name: "web", Image: "img:v1", Port: 8080},
		{Name: "api", Image: "img:v1", Port: 8081},
		{Name: "other", Image: "img:v1", Port: 8082},
	} {
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatalf("SaveDesiredService(%s) error = %v", svc.Name, err)
		}
	}
	if err := db.UpdateServiceProject(ctx, "web", "proj_1"); err != nil {
		t.Fatalf("UpdateServiceProject(web) error = %v", err)
	}
	if err := db.UpdateServiceProject(ctx, "api", "proj_1"); err != nil {
		t.Fatalf("UpdateServiceProject(api) error = %v", err)
	}
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EngineRedis, Version: "7"}); err != nil {
		t.Fatalf("SaveDesiredDatabase(main) error = %v", err)
	}
	if err := db.UpdateDatabaseProject(ctx, "main", "proj_1"); err != nil {
		t.Fatalf("UpdateDatabaseProject(main) error = %v", err)
	}
}

// fakeProjectLifecycleAppStore/fakeProjectLifecycleDatabaseStore/
// fakeProjectLifecycleProjectStore are hand-written fakes, the same
// "not a mocking framework" convention fakeDrainAppStore (nodes_test.go)
// already establishes, used only by
// TestHandleStopProject_PartialFailure: a real *store.DB has no way to
// make UpdateServiceSuspended fail for one specific service on demand.
type fakeProjectLifecycleAppStore struct {
	services    []store.DesiredService
	failOnName  string
	failErr     error
	updateCalls []string
}

func (f *fakeProjectLifecycleAppStore) SaveDesiredService(context.Context, store.DesiredService) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) GetDesiredService(context.Context, string) (*store.DesiredService, error) {
	return nil, store.ErrServiceNotFound
}
func (f *fakeProjectLifecycleAppStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleAppStore) DeleteDesiredService(context.Context, string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) ListAppStreamsForService(context.Context, string) ([]store.AppStream, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceNode(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) ListDesiredServicesByNode(context.Context, string) ([]store.DesiredService, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleAppStore) ListDesiredServicesByProject(context.Context, string) ([]store.DesiredService, error) {
	return f.services, nil
}
func (f *fakeProjectLifecycleAppStore) ListDesiredServicesByEnvironment(context.Context, string) ([]store.DesiredService, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleAppStore) RestartService(context.Context, string) error { return nil }
func (f *fakeProjectLifecycleAppStore) UpdateServiceProject(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceStorageTarget(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceSuspended(_ context.Context, name string, _ bool) error {
	f.updateCalls = append(f.updateCalls, name)
	if name == f.failOnName {
		return f.failErr
	}
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceApp(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceLogDrain(context.Context, string, *store.LogDrain) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServicePreviewEnvOverride(context.Context, string, string, *string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceEgressPolicy(context.Context, string, *store.ServiceEgressPolicy) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceVolumes(context.Context, string, []store.ServiceVolume) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) UpdateServiceDatabaseAttachment(context.Context, string, *store.DatabaseAttachment) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServiceVaultEnvVar(context.Context, string, string, *store.VaultEnvRef) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServiceDatabaseEnvVar(context.Context, string, string, *store.DatabaseEnvRef) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServiceAutoRollbackOnCrashloop(context.Context, string, bool) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServiceAutoRollbackOnSLOBurn(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServiceExecEnabled(context.Context, string, bool) error {
	return nil
}
func (f *fakeProjectLifecycleAppStore) SetServiceBadgeEnabled(context.Context, string, bool) error {
	return nil
}

type fakeProjectLifecycleDatabaseStore struct {
	databases   []store.DesiredDatabase
	failOnName  string
	failErr     error
	updateCalls []string
}

func (f *fakeProjectLifecycleDatabaseStore) GetDatabaseFence(context.Context, string) (*store.DatabaseFence, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleDatabaseStore) LockDatabaseFence(string) func() { return func() {} }

func (fakeProjectLifecycleDatabaseStore) SaveDesiredDatabase(context.Context, store.DesiredDatabase) error {
	return nil
}
func (fakeProjectLifecycleDatabaseStore) GetDesiredDatabase(context.Context, string) (*store.DesiredDatabase, error) {
	return nil, store.ErrDatabaseNotFound
}
func (fakeProjectLifecycleDatabaseStore) ListDesiredDatabases(context.Context) ([]store.DesiredDatabase, error) {
	return nil, nil
}
func (fakeProjectLifecycleDatabaseStore) DeleteDesiredDatabase(context.Context, string) error {
	return nil
}
func (fakeProjectLifecycleDatabaseStore) UpdateDatabaseNode(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleDatabaseStore) ListDesiredDatabasesByNode(context.Context, string) ([]store.DesiredDatabase, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleDatabaseStore) ListDesiredDatabasesByProject(context.Context, string) ([]store.DesiredDatabase, error) {
	return f.databases, nil
}
func (fakeProjectLifecycleDatabaseStore) UpdateDatabaseProject(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleDatabaseStore) UpdateDatabaseSuspended(_ context.Context, name string, _ bool) error {
	f.updateCalls = append(f.updateCalls, name)
	if name == f.failOnName {
		return f.failErr
	}
	return nil
}
func (f *fakeProjectLifecycleDatabaseStore) StartDatabaseUnlessUpgrading(ctx context.Context, name string) error {
	return f.UpdateDatabaseSuspended(ctx, name, false)
}
func (fakeProjectLifecycleDatabaseStore) SetDatabaseBackupSchedule(context.Context, string, string, string, int, int) error {
	return nil
}
func (fakeProjectLifecycleDatabaseStore) SetDatabaseBackupPaused(context.Context, string, bool) error {
	return nil
}
func (fakeProjectLifecycleDatabaseStore) SetDatabasePITR(context.Context, string, bool, string) error {
	return nil
}
func (fakeProjectLifecycleDatabaseStore) SetDatabasePublicAccess(context.Context, string, bool, int, string) (int, error) {
	return 0, nil
}

type fakeProjectLifecycleProjectStore struct {
	project *store.Project
}

func (f *fakeProjectLifecycleProjectStore) SaveProject(context.Context, store.Project) error {
	return nil
}
func (f *fakeProjectLifecycleProjectStore) GetProject(_ context.Context, id string) (store.Project, error) {
	if f.project != nil && f.project.ID == id {
		return *f.project, nil
	}
	return store.Project{}, store.ErrProjectNotFound
}
func (f *fakeProjectLifecycleProjectStore) ListProjects(context.Context) ([]store.Project, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleProjectStore) RenameProject(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleProjectStore) DeleteProject(context.Context, string) error { return nil }
func (f *fakeProjectLifecycleProjectStore) SetProjectEnvVars(context.Context, string, map[string]string) error {
	return nil
}
func (f *fakeProjectLifecycleProjectStore) ListProjectEnvVars(context.Context, string) (map[string]string, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleProjectStore) ListProjectEnvVarsDetailed(context.Context, string) ([]store.SharedEnvVar, error) {
	return nil, nil
}
func (f *fakeProjectLifecycleProjectStore) SetProjectSecretEnvVar(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleProjectStore) DeleteProjectSecretEnvVar(context.Context, string, string) error {
	return nil
}
func (f *fakeProjectLifecycleProjectStore) ListProjectSecretEnvKeys(context.Context, string) ([]string, error) {
	return nil, nil
}

// TestHandleStopProject_PartialFailure: one app out of several fails to
// suspend. The handler must keep going through the remaining apps and report
// the failure per resource. Databases stay up because the failed app is still
// running and its use of them cannot be ruled out.
func TestHandleStopProject_PartialFailure(t *testing.T) {
	apps := &fakeProjectLifecycleAppStore{
		services: []store.DesiredService{
			{Name: "api"}, {Name: "web"}, {Name: "worker"},
		},
		failOnName: "web",
		failErr:    errors.New("write conflict"),
	}
	databases := &fakeProjectLifecycleDatabaseStore{
		databases: []store.DesiredDatabase{{Name: "cache"}, {Name: "main"}},
	}
	projects := &fakeProjectLifecycleProjectStore{project: &store.Project{ID: "proj_1", Name: "demo"}}

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.apps, rt.databases, rt.projects = apps, databases, projects

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/stop", ""))

	got := decodeProjectLifecycleResponse(t, rec)
	if len(got.SucceededApps) != 2 || got.SucceededApps[0] != "api" || got.SucceededApps[1] != "worker" {
		t.Fatalf("SucceededApps = %v, want [api worker] (must keep going past the failure)", got.SucceededApps)
	}
	if len(got.FailedApps) != 1 || got.FailedApps[0] != "web" {
		t.Fatalf("FailedApps = %v, want [web]", got.FailedApps)
	}
	if len(got.SucceededDatabases) != 0 || len(got.SkippedDatabases) != 2 {
		t.Fatalf("databases = succeeded %v skipped %v, want none stopped and both skipped while an app is left running", got.SucceededDatabases, got.SkippedDatabases)
	}
	if len(apps.updateCalls) != 3 {
		t.Fatalf("UpdateServiceSuspended call count = %d, want 3: every listed app must be attempted", len(apps.updateCalls))
	}
	if len(databases.updateCalls) != 0 {
		t.Fatalf("UpdateDatabaseSuspended call count = %d, want 0 while an app is left running", len(databases.updateCalls))
	}
}

// TestHandleStopProject_DatabasePartialFailure: with every app stopped, one
// database failing must not stop the others from being attempted.
func TestHandleStopProject_DatabasePartialFailure(t *testing.T) {
	apps := &fakeProjectLifecycleAppStore{services: []store.DesiredService{{Name: "api"}}}
	databases := &fakeProjectLifecycleDatabaseStore{
		databases:  []store.DesiredDatabase{{Name: "cache"}, {Name: "main"}},
		failOnName: "main",
		failErr:    errors.New("write conflict"),
	}
	projects := &fakeProjectLifecycleProjectStore{project: &store.Project{ID: "proj_1", Name: "demo"}}

	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.apps, rt.databases, rt.projects = apps, databases, projects

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/projects/proj_1/stop", ""))

	got := decodeProjectLifecycleResponse(t, rec)
	if len(got.SucceededDatabases) != 1 || got.SucceededDatabases[0] != "cache" {
		t.Fatalf("SucceededDatabases = %v, want [cache]", got.SucceededDatabases)
	}
	if len(got.FailedDatabases) != 1 || got.FailedDatabases[0] != "main" {
		t.Fatalf("FailedDatabases = %v, want [main]", got.FailedDatabases)
	}
	if len(databases.updateCalls) != 2 {
		t.Fatalf("UpdateDatabaseSuspended call count = %d, want 2: every listed database must be attempted", len(databases.updateCalls))
	}
}

func (f *fakeProjectLifecycleAppStore) SetServiceSelfHealOverride(context.Context, string, string) error {
	return nil
}

func (f *fakeProjectLifecycleAppStore) UpdateServiceHealth(context.Context, string, *store.ServiceHealth) error {
	return nil
}

func (f *fakeProjectLifecycleAppStore) SetServiceBranchEnvOverride(context.Context, string, string, string, string, bool) (string, error) {
	return "", nil
}

func (f *fakeProjectLifecycleAppStore) DeleteServiceBranchEnvOverride(context.Context, string, string) error {
	return nil
}

func (f *fakeProjectLifecycleAppStore) ListServiceBranchEnvOverrides(context.Context, string) ([]store.ServiceBranchEnvOverride, error) {
	return nil, nil
}
