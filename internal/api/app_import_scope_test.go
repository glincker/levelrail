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
	user := storeUserWithAbilitiesForTest(t, h.db, "member-a@example.com", []string{AbilityRead, AbilityWrite})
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
	post := func(to string) *httptest.ResponseRecorder {
		body := `{"platform":"coolify","url":"` + h.src.URL + `","token":"` + fakecoolify.Token + `","allow_loopback":true,"mappings":[{"from":"old-db","to":"` + to + `"}]}`
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, appImportBase+"/plan", body))
		return rec
	}
	hidden := post(application.DatabaseHost("team-b-db", rt.meshZone))
	missing := post(application.DatabaseHost("no-such-db", rt.meshZone))
	if hidden.Code != missing.Code {
		t.Fatalf("hidden = %d, missing = %d: existence oracle", hidden.Code, missing.Code)
	}
	if strings.Contains(hidden.Body.String(), "team-b-db") {
		t.Errorf("response names the hidden database: %s", hidden.Body.String())
	}
}
