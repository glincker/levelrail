package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport/fakecoolify"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// seedImportProjects makes two projects with one environment and database each
// and returns a restricted instance member granted project A's environment only.
// Team members never reach import (instance wide gate), so grants are the
// membership model that can actually pass the gate.
func seedImportProjects(t *testing.T, h *appImportHarness, dbA, dbB string) *http.Cookie {
	t.Helper()
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, s := range []struct{ proj, env, database string }{
		{"proj_scope_a", "env_scope_a", dbA},
		{"proj_scope_b", "env_scope_b", dbB},
	} {
		must(h.db.SaveProject(ctx, store.Project{ID: s.proj, Name: s.proj, CreatedAt: "2026-10-01T00:00:00Z"}))
		must(h.db.SaveEnvironment(ctx, store.Environment{ID: s.env, ProjectID: s.proj, Name: "prod", CreatedAt: "2026-10-01T00:00:00Z"}))
		must(h.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: s.database, Engine: store.EnginePostgres, Version: "16"}))
		must(h.db.UpdateDatabaseProject(ctx, s.database, s.proj))
		must(h.db.SetDatabaseEnvironment(ctx, s.database, s.env))
	}
	u := storeUserWithAbilitiesForTest(t, h.db, "member@scope-a.test", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	must(h.db.CreateRole(ctx, store.Role{ID: "role_scope_member", Name: "scope-member", Abilities: []string{AbilityRead, AbilityWrite, AbilityWriteSensitive}, Visibility: store.RoleVisibilityGranted}))
	must(h.db.SetUserRole(ctx, u.ID, "role_scope_member"))
	must(h.db.SetUserEnvironmentGrants(ctx, u.ID, []string{"env_scope_a"}))
	return sessionCookieForTest(t, h.rt, u.ID)
}

// A member of project A must not see, map to or collide with project B's database.
func TestAppImportProjectMembershipHidesOtherProjectDatabase(t *testing.T) {
	h := newAppImportHarness(t)
	cookie := seedImportProjects(t, h, "scope-a-db", "scope-b-db")
	rt := h.rt

	ictx, err := rt.importScopedContext(authedRequest(t, cookie, http.MethodGet, appImportBase+"/sessions", ""))
	if err != nil {
		t.Fatal(err)
	}
	got, managed, err := rt.appImportContext(ictx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Targets["scope-a-db"]; !ok {
		t.Errorf("own project database missing from targets: %v", got.Targets)
	}
	if _, ok := got.Targets["scope-b-db"]; ok {
		t.Errorf("other project database listed in targets: %v", got.Targets)
	}
	if len(managed) != 1 {
		t.Errorf("managed hosts = %v, want only the member's database", managed)
	}

	post := func(to string) (int, string) {
		body := `{"platform":"coolify","url":"` + h.src.URL + `","token":"` + fakecoolify.Token + `","allow_loopback":true,"mappings":[{"from":"old-db","to":"` + to + `"}]}`
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, appImportBase+"/plan", body))
		return rec.Code, rec.Body.String()
	}
	hiddenHost := application.DatabaseHost("scope-b-db", rt.meshZone)
	missingHost := application.DatabaseHost("no-such-db", rt.meshZone)
	hc, hb := post(hiddenHost)
	mc, mb := post(missingHost)
	hb = strings.ReplaceAll(strings.ReplaceAll(hb, hiddenHost, "TARGET"), "scope-b-db", "NAME")
	mb = strings.ReplaceAll(strings.ReplaceAll(mb, missingHost, "TARGET"), "no-such-db", "NAME")
	if hc != mc || hb != mb {
		t.Errorf("other project target plans differently from a missing one:\nhidden %d: %s\nmissing %d: %s", hc, hb, mc, mb)
	}
}

// Another project's database named like a compose service must not change the plan.
func TestAppImportProjectMembershipIgnoresCollidingDatabase(t *testing.T) {
	plan := func(otherDB string) string {
		h := newAppImportHarness(t)
		cookie := seedImportProjects(t, h, "scope-a-db", otherDB)
		rec := serve(h.rt, authedRequest(t, cookie, http.MethodPost, appImportBase+"/plan", composeImportBody(t, "managed")))
		if rec.Code != http.StatusOK {
			t.Fatalf("plan with other database %q = %d: %s", otherDB, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if got, want := plan("db"), plan("unrelated-db"); got != want {
		t.Errorf("other project's colliding database changes the plan:\ngot:  %s\nwant: %s", got, want)
	}
}
