package api

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDriftFollowsReadAccess(t *testing.T) {
	rt, tok, _ := newScopedListFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/drift", nil)
	req.Header.Set("Authorization", "Bearer "+tok)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"apps_checked":1`) || strings.Contains(body, "beta") {
		t.Fatalf("drift = %d %s", rec.Code, body)
	}
}

func TestOrgIsolation_Drift(t *testing.T) {
	f := newOrgFixture(t)
	req := httptest.NewRequest(http.MethodGet, "/api/v1/drift", nil)
	req.AddCookie(f.cookies[store.TeamRoleDeveloper])
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || strings.Contains(body, `"apps_checked":0`) || orgLeakIn(body) != "" {
		t.Fatalf("drift = %d %s", rec.Code, body)
	}
}
