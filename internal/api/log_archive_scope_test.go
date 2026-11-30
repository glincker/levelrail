package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	arcTeam    = "org_arc_tenant"
	arcProject = "proj_arc_tenant"
	arcDefProj = "proj_arc_default"
	arcEnvA    = "env_arc_a"
	arcEnvB    = "env_arc_b"
	arcTenant  = "t-web"
	arcAppA    = "web"
	arcAppB    = "api"
	arcGone    = "gone"
)

func arcKey(app string) string {
	return "log-archive/service/" + app + "/2026/09/24/00/1.ndjson.gz"
}

const arcLooseKey = "log-archive/other/x/2026/09/24/00/1.ndjson.gz"

type arcScopeEnv struct {
	*storageEnv
	destID string
}

func (e *arcScopeEnv) get(t *testing.T, c *http.Cookie, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, c, http.MethodGet, target, ""))
	return rec
}

func (e *arcScopeEnv) user(t *testing.T, email string, abilities []string, teamID, role string) *http.Cookie {
	t.Helper()
	u, err := e.rt.createLocalUserInTeam(context.Background(), email, "", teamMatrixPassword, abilities, teamID, role)
	if err != nil {
		t.Fatal(err)
	}
	return sessionCookieForTest(t, e.rt, u.ID)
}

func (e *arcScopeEnv) userID(t *testing.T, email string) string {
	t.Helper()
	u, err := e.db.GetUserByEmail(context.Background(), email)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID
}

func (e *arcScopeEnv) list(t *testing.T, c *http.Cookie) string {
	t.Helper()
	rec := e.get(t, c, "/api/v1/log-archive/objects?target_id="+e.destID)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func (e *arcScopeEnv) download(t *testing.T, c *http.Cookie, key string) int {
	t.Helper()
	return e.get(t, c, "/api/v1/log-archive/objects/download?target_id="+e.destID+"&key="+key).Code
}

// newArcScopeEnv has a tenant team app, two default team apps in envs A and
// B, an object of a deleted app and one that belongs to no app.
func newArcScopeEnv(t *testing.T) *arcScopeEnv {
	t.Helper()
	se := newStorageEnv(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(se.db.SaveOrganization(ctx, store.Organization{ID: arcTeam, Name: arcTeam, CreatedAt: "2026-10-01T00:00:00Z"}))
	must(se.db.SaveProject(ctx, store.Project{ID: arcProject, Name: arcProject, CreatedAt: "2026-10-01T00:00:00Z"}))
	must(se.db.SetProjectOrganization(ctx, arcProject, arcTeam))
	must(se.db.SaveProject(ctx, store.Project{ID: arcDefProj, Name: arcDefProj, CreatedAt: "2026-10-01T00:00:00Z"}))
	for _, env := range []string{arcEnvA, arcEnvB} {
		must(se.db.SaveEnvironment(ctx, store.Environment{ID: env, ProjectID: arcDefProj, Name: env, CreatedAt: "2026-10-01T00:00:00Z"}))
	}
	for app, env := range map[string]string{arcAppA: arcEnvA, arcAppB: arcEnvB, arcTenant: ""} {
		must(se.db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: "nginx:1", Port: 80}))
		if env != "" {
			must(se.db.UpdateServiceProject(ctx, app, arcDefProj))
			must(se.db.SetServiceEnvironment(ctx, app, env))
		}
	}
	must(se.db.UpdateServiceProject(ctx, arcTenant, arcProject))
	d := se.createDestination(t, "")
	now := time.Now().UTC()
	for _, app := range []string{arcTenant, arcAppA, arcAppB, arcGone} {
		se.srv.Put(arcKey(app), []byte("gzbytes"), now)
	}
	se.srv.Put(arcLooseKey, []byte("gzbytes"), now)
	return &arcScopeEnv{storageEnv: se, destID: d.ID}
}

func TestLogArchiveScope_DefaultMemberCannotReachTenantArchives(t *testing.T) {
	e := newArcScopeEnv(t)
	if rec := e.do(t, http.MethodPut, "/api/v1/log-archive/policy", `{"app_name":"`+arcTenant+`","target_id":"`+e.destID+`","interval":"1h","retention_days":7}`); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("seed policy = %d: %s", rec.Code, rec.Body.String())
	}
	member := e.user(t, "member@default.test", fullInstanceArcAbilities, "", "")
	if body := e.list(t, member); strings.Contains(body, "service/"+arcTenant+"/") || !strings.Contains(body, "service/"+arcAppA+"/") {
		t.Fatalf("default member list = %s", body)
	}
	if code := e.download(t, member, arcKey(arcTenant)); code != http.StatusNotFound {
		t.Fatalf("download tenant object = %d, want 404", code)
	}
	if rec := e.get(t, member, "/api/v1/log-archive/objects?target_id="+e.destID+"&app="+arcTenant); rec.Code != http.StatusNotFound {
		t.Fatalf("list tenant app = %d, want 404", rec.Code)
	}
	if rec := e.get(t, member, "/api/v1/log-archive/policies"); strings.Contains(rec.Body.String(), arcTenant) {
		t.Fatalf("policy list shows a tenant app: %s", rec.Body.String())
	}
	for _, key := range []string{arcKey(arcAppA), arcKey(arcGone), arcLooseKey} {
		if code := e.download(t, member, key); code != http.StatusOK {
			t.Fatalf("default member download %s = %d, want 200", key, code)
		}
	}
}

var fullInstanceArcAbilities = []string{AbilityRead, AbilityReadSensitive, AbilityWrite, AbilityWriteSensitive}

func TestLogArchiveScope_EnvironmentGrantLimitsArchives(t *testing.T) {
	e := newArcScopeEnv(t)
	ctx := context.Background()
	guest := storeUserWithAbilitiesForTest(t, e.db, "guest@example.com", []string{AbilityRead})
	if err := e.db.CreateRole(ctx, store.Role{ID: "role_arc_env", Name: "arc-env", Abilities: []string{AbilityRead}, Visibility: store.RoleVisibilityGranted}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetUserRole(ctx, guest.ID, "role_arc_env"); err != nil {
		t.Fatal(err)
	}
	if err := e.db.SetUserEnvironmentGrants(ctx, guest.ID, []string{arcEnvA}); err != nil {
		t.Fatal(err)
	}
	c := sessionCookieForTest(t, e.rt, guest.ID)
	body := e.list(t, c)
	if !strings.Contains(body, "service/"+arcAppA+"/") || strings.Contains(body, "service/"+arcAppB+"/") {
		t.Fatalf("env A guest list = %s", body)
	}
	if code := e.download(t, c, arcKey(arcAppB)); code != http.StatusNotFound {
		t.Fatalf("download env B object = %d, want 404", code)
	}
	if code := e.download(t, c, arcKey(arcAppA)); code != http.StatusOK {
		t.Fatalf("download env A object = %d, want 200", code)
	}
}

func TestLogArchiveScope_TenantCannotReachOtherArchives(t *testing.T) {
	e := newArcScopeEnv(t)
	owner := e.user(t, "owner@tenant.test", store.TeamRoleAbilities(store.TeamRoleOwner), arcTeam, store.TeamRoleOwner)
	rec := e.get(t, owner, "/api/v1/log-archive/objects?target_id="+e.destID)
	for _, leak := range []string{"service/" + arcAppA + "/", "service/" + arcAppB + "/", "service/" + arcGone + "/", "other/x/"} {
		if rec.Code == http.StatusOK || strings.Contains(rec.Body.String(), leak) {
			t.Fatalf("tenant list = %d, shows %s: %s", rec.Code, leak, rec.Body.String())
		}
	}
	for _, key := range []string{arcKey(arcAppA), arcKey(arcGone), arcLooseKey} {
		if code := e.download(t, owner, key); code == http.StatusOK {
			t.Fatalf("tenant download %s = %d, want refused", key, code)
		}
	}
	scope, err := e.rt.principalTeamScope(context.Background(), store.PrincipalTypeUser, e.userID(t, "owner@tenant.test"))
	if err != nil {
		t.Fatal(err)
	}
	s := &archiveScope{rt: e.rt, ctx: context.Background(), teams: scope, seen: map[string]bool{}}
	if ok, _ := s.allows(""); ok {
		t.Fatal("tenant may read objects of no app")
	}
}

func TestLogArchiveScope_RootKeepsFullAccess(t *testing.T) {
	e := newArcScopeEnv(t)
	body := e.list(t, e.cookie)
	for _, want := range []string{arcTenant, arcAppA, arcAppB, arcGone} {
		if !strings.Contains(body, "service/"+want+"/") {
			t.Fatalf("root list misses %s: %s", want, body)
		}
	}
	for _, key := range []string{arcKey(arcTenant), arcKey(arcAppB), arcLooseKey} {
		if code := e.download(t, e.cookie, key); code != http.StatusOK {
			t.Fatalf("root download %s = %d, want 200", key, code)
		}
	}
}
