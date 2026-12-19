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

	foreign := application.DatabaseHost("team-b-db", rt.meshZone)
	body := `{"platform":"coolify","url":"` + h.src.URL + `","token":"` + fakecoolify.Token + `","allow_loopback":true,"mappings":[{"from":"old-db","to":"` + foreign + `"}]}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, appImportBase+"/sessions", body))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("mapping to a foreign database = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "team-b-db") {
		t.Errorf("refusal names the foreign database: %s", rec.Body.String())
	}

	own := application.DatabaseHost("team-a-db", rt.meshZone)
	body = strings.Replace(body, foreign, own, 1)
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, appImportBase+"/sessions", body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("mapping to an allowed database = %d, want 201: %s", rec.Code, rec.Body.String())
	}
}
