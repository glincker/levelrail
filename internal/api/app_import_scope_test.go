package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/platformimport/fakecoolify"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// A caller denied one database must not see it as a target nor map to it.
func TestAppImportScopeHidesAndRefusesForeignDatabase(t *testing.T) {
	h := newAppImportHarness(t)
	ctx := context.Background()
	for _, n := range []string{"team-a-db", "team-b-db"} {
		if err := h.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: n, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	user := storeUserWithAbilitiesForTest(t, h.db, "member-a@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
	attachTestPolicy(t, h.db, "deny-b-db", "Deny", "*", "database:team-b-db", store.PrincipalTypeUser, user.ID)
	cookie := sessionCookieForTest(t, h.rt, user.ID)

	rt := h.rt
	ictx, err := rt.importScopedContext(authedRequest(t, cookie, http.MethodGet, appImportBase+"/sessions", ""))
	if err != nil {
		t.Fatal(err)
	}
	got, managed, err := rt.appImportContext(ictx)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := got.Targets["team-a-db"]; !ok {
		t.Errorf("allowed database missing from targets: %v", got.Targets)
	}
	if _, ok := got.Targets["team-b-db"]; ok {
		t.Errorf("foreign database listed in targets: %v", got.Targets)
	}
	if len(managed) != 1 {
		t.Errorf("managed hosts = %v, want only the allowed database", managed)
	}

	// A hidden database and a missing one must answer identically.
	post := func(to string) string {
		body := `{"platform":"coolify","url":"` + h.src.URL + `","token":"` + fakecoolify.Token + `","allow_loopback":true,"mappings":[{"from":"old-db","to":"` + to + `"}]}`
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, appImportBase+"/plan", body))
		if rec.Code != http.StatusOK {
			t.Fatalf("plan with target %s = %d: %s", to, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	hiddenHost := application.DatabaseHost("team-b-db", rt.meshZone)
	missingHost := application.DatabaseHost("no-such-db", rt.meshZone)
	hidden := strings.ReplaceAll(strings.ReplaceAll(post(hiddenHost), hiddenHost, "TARGET"), "team-b-db", "NAME")
	missing := strings.ReplaceAll(strings.ReplaceAll(post(missingHost), missingHost, "TARGET"), "no-such-db", "NAME")
	if hidden != missing {
		t.Errorf("hidden and missing targets plan differently:\nhidden:  %s\nmissing: %s", hidden, missing)
	}
}

// A hidden database that collides with a compose database name must plan
// like no collision at all, or its name leaks through the plan.
func TestAppImportComposeIgnoresHiddenCollidingDatabase(t *testing.T) {
	plan := func(hide bool) string {
		h := newAppImportHarness(t)
		cookie := h.cookie
		if hide {
			if err := h.db.SaveDesiredDatabase(context.Background(), store.DesiredDatabase{Name: "db", Engine: store.EnginePostgres, Version: "16"}); err != nil {
				t.Fatal(err)
			}
			user := storeUserWithAbilitiesForTest(t, h.db, "scoped@example.com", []string{AbilityRead, AbilityWrite, AbilityWriteSensitive})
			attachTestPolicy(t, h.db, "deny-db", "Deny", "*", "database:db", store.PrincipalTypeUser, user.ID)
			cookie = sessionCookieForTest(t, h.rt, user.ID)
		}
		rec := serve(h.rt, authedRequest(t, cookie, http.MethodPost, appImportBase+"/plan", composeImportBody(t, "managed")))
		if rec.Code != http.StatusOK {
			t.Fatalf("plan (hidden=%v) = %d: %s", hide, rec.Code, rec.Body.String())
		}
		return rec.Body.String()
	}
	if got, want := plan(true), plan(false); got != want {
		t.Errorf("hidden colliding database changes the plan:\ngot:  %s\nwant: %s", got, want)
	}
}
