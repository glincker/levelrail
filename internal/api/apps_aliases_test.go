package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppAliasesRoutes_RequireAuth(t *testing.T) {
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/apps/web/aliases"},
		{http.MethodPut, "/api/v1/apps/web/aliases"},
	})
}

func TestHandleSetAppAliases_ValidatesAndConflicts(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	env := map[string]string{"LEVELRAIL_DNS_INTERNAL_NAMES_ENABLED": "true"}
	rt.runtimeSettings = runtimesettings.New(db, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	seedWebAppForTest(t, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "billing", Image: "img:v1", Port: 80, InternalDNSNames: []string{"cache"}}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	put := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/aliases", body))
		return rec
	}

	if rec := put(`{"aliases":["DB"," store "]}`); rec.Code != http.StatusOK {
		t.Fatalf("set status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/aliases", ""))
	var got appAliasesBody
	if err := json.NewDecoder(rec.Body).Decode(&got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if strings.Join(got.Aliases, ",") != "db,store" {
		t.Errorf("aliases = %v, want normalized db,store", got.Aliases)
	}
	if rec := put(`{"aliases":["bad_name"]}`); rec.Code != http.StatusBadRequest {
		t.Errorf("syntax status = %d, want 400", rec.Code)
	}
	if rec := put(`{"aliases":["cache"]}`); rec.Code != http.StatusConflict {
		t.Errorf("clash with another app alias status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"aliases":["billing"]}`); rec.Code != http.StatusConflict {
		t.Errorf("clash with another app name status = %d, want 409", rec.Code)
	}
	if rec := put(`{"aliases":[]}`); rec.Code != http.StatusOK {
		t.Errorf("clear status = %d, want 200", rec.Code)
	}
}
