package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/trafficpolicy"
)

func TestHandleGetDomainRedirect_NoneConfigured(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/domains/app.example.com/redirect", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got domainRedirectResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Enabled {
		t.Errorf("got = %+v, want disabled before anything is configured", got)
	}
}

func TestHandleGetDomainRedirect_DomainNotOwnedByApp(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/domains/other.example.com/redirect", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d for a domain the app does not own", rec.Code, http.StatusNotFound)
	}
	if body := rec.Body.String(); !strings.Contains(body, "other.example.com") || !strings.Contains(body, "add it to the app first") {
		t.Errorf("body = %s, want the domain named and a hint to add it first", body)
	}
}

func TestHandleGetDomainRedirect_AppNotFound(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/missing/domains/app.example.com/redirect", ""))
	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want %d", rec.Code, http.StatusNotFound)
	}
}

func TestHandleSetDomainRedirect_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	body := `{"target_url":"https://example.com","status_code":301}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got domainRedirectResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if !got.Enabled || got.TargetURL != "https://example.com" || got.StatusCode != 301 {
		t.Errorf("got = %+v, want Enabled=true TargetURL=https://example.com StatusCode=301", got)
	}

	row, found, err := db.GetDomainRedirect(context.Background(), "app.example.com")
	if err != nil {
		t.Fatalf("GetDomainRedirect() error = %v", err)
	}
	if !found || row.TargetURL != "https://example.com" || row.StatusCode != 301 {
		t.Errorf("GetDomainRedirect() = %+v, found=%v, want the same values persisted", row, found)
	}
}

func TestHandleSetDomainRedirect_DefaultsStatusCodeToPermanent(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	body := `{"target_url":"https://example.com"}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got domainRedirectResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.StatusCode != store.DomainRedirectPermanent {
		t.Errorf("StatusCode = %d, want %d as the default when omitted", got.StatusCode, store.DomainRedirectPermanent)
	}
}

func TestHandleSetDomainRedirect_MissingTargetURL_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", `{}`))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d for a missing target_url", rec.Code, http.StatusBadRequest)
	}
}

func TestHandleSetDomainRedirect_MalformedTargetURL_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	tests := []string{
		`{"target_url":"not-a-url"}`,
		`{"target_url":"/relative/path"}`,
		`{"target_url":"ftp://example.com"}`,
	}
	for _, body := range tests {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", body))
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body = %s: status = %d, want %d for a malformed target_url", body, rec.Code, http.StatusBadRequest)
		}
	}
}

func TestHandleSetDomainRedirect_InvalidStatusCode_Rejected(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	body := `{"target_url":"https://example.com","status_code":404}`
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", body))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want %d for an invalid status_code", rec.Code, http.StatusBadRequest)
	}
}

func TestHandleClearDomainRedirect_Success(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	rt.Handler().ServeHTTP(httptest.NewRecorder(), authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", `{"target_url":"https://example.com"}`))

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/domains/app.example.com/redirect", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	if _, found, err := db.GetDomainRedirect(context.Background(), "app.example.com"); err != nil {
		t.Fatalf("GetDomainRedirect() error = %v", err)
	} else if found {
		t.Errorf("found = true, want false after clearing")
	}
}

func TestHandleClearDomainRedirect_Idempotent(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	cookie := loginTestSession(t, rt, db)

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web/domains/app.example.com/redirect", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d on an already-cleared domain, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
}

// TestDomainRedirectWriteRoutes_PlainWriteToken_Forbidden proves PUT/
// DELETE .../domains/{domain}/redirect sit behind AbilityDeploy, not
// just AbilityWrite, mirroring
// TestDomainWAFWriteRoutes_PlainWriteToken_Forbidden's identical shape
// for the sibling route.
func TestDomainRedirectWriteRoutes_PlainWriteToken_Forbidden(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	ctx := context.Background()

	const plaintext = "write-scoped-token" //nolint:gosec // fake fixture, not a real credential
	if err := db.SaveAPIToken(ctx, store.APIToken{
		ID: "tok_write", Name: "writer", TokenHash: hashToken(plaintext), Abilities: []string{AbilityWrite}, CreatedAt: time.Now(),
	}); err != nil {
		t.Fatalf("seed token: %v", err)
	}

	req := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect", strings.NewReader(`{"target_url":"https://example.com"}`))
	req.Header.Set("Authorization", "Bearer "+plaintext)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("status = %d, want %d: a plain write token must not reach the domain redirect write", rec.Code, http.StatusForbidden)
	}
}

func TestDomainRedirectRoutes_RequireAuth(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)

	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/apps/web/domains/app.example.com/redirect"},
		{http.MethodPut, "/api/v1/apps/web/domains/app.example.com/redirect"},
		{http.MethodDelete, "/api/v1/apps/web/domains/app.example.com/redirect"},
	})
}

func TestAppOwnsDomain_DomainRedirectEnvironmentDomain(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "other", Image: "img:v1", Port: 8080, Domains: []string{"other.example.com"},
	}); err != nil {
		t.Fatalf("SaveDesiredService() error = %v", err)
	}
	seedStageDomains(t, db, map[string][]string{"web": {"stage.example.com"}, "other": {"stage.other.example.com"}})
	cookie := loginTestSession(t, rt, db)
	for host, want := range map[string]int{
		"stage.example.com":       http.StatusOK,
		"stage.other.example.com": http.StatusNotFound,
		"other.example.com":       http.StatusNotFound,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/"+host+"/redirect", `{"target_url":"https://example.net"}`))
		if rec.Code != want {
			t.Errorf("%s status = %d, want %d, body = %s", host, rec.Code, want, rec.Body.String())
		}
	}
}

func TestHandleSetDomainRedirect_WildcardLoop(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "*.example.com", "claimed.example.com")
	cookie := loginTestSession(t, rt, db)
	for target, want := range map[string]int{
		"https://www.example.com":     http.StatusConflict,
		"https://claimed.example.com": http.StatusOK,
		"https://example.com":         http.StatusOK,
		"https://a.b.example.com":     http.StatusOK,
	} {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/*.example.com/redirect", `{"target_url":"`+target+`"}`))
		if rec.Code != want {
			t.Errorf("%s status = %d, want %d, body = %s", target, rec.Code, want, rec.Body.String())
		}
	}
}

// seedStageDomains gives each app a domain set in a "stage" environment no app is tagged with.
func seedStageDomains(t *testing.T, db *store.DB, sets map[string][]string) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveProject(ctx, store.Project{ID: "proj_1", Name: "shop", CreatedAt: "2026-01-01T00:00:00Z"}); err != nil {
		t.Fatalf("SaveProject() error = %v", err)
	}
	env := store.Environment{ID: "env-stage", ProjectID: "proj_1", Name: "stage", CreatedAt: "2026-01-01T00:00:00Z"}
	if err := db.SaveEnvironment(ctx, env); err != nil {
		t.Fatalf("SaveEnvironment() error = %v", err)
	}
	for app, hosts := range sets {
		if _, _, err := db.EditServiceEnvironmentDomains(ctx, app, env.ID, func([]string) ([]string, error) { return hosts, nil }); err != nil {
			t.Fatalf("EditServiceEnvironmentDomains() error = %v", err)
		}
	}
}

func TestSetDomainCanonical_EnvironmentOnlyDomain(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomain(t, db)
	seedStageDomains(t, db, map[string][]string{"web": {"stage.example.com"}})
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	apply := func(preset string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/domains/stage.example.com/redirects/canonical", `{"preset":"`+preset+`"}`))
		return rec
	}
	for _, preset := range []string{trafficpolicy.PresetWWWToApex, trafficpolicy.PresetApexToWWW} {
		if rec := apply(preset); rec.Code != http.StatusConflict {
			t.Fatalf("%s status = %d, want 409, body = %s", preset, rec.Code, rec.Body.String())
		}
	}
	svc, err := db.GetDesiredService(ctx, "web")
	if err != nil || !slices.Equal(svc.Domains, []string{"app.example.com"}) {
		t.Fatalf("default domains = %v, %v", svc.Domains, err)
	}
	if err := db.SetDomainRedirect(ctx, "stage.example.com", "https://www.stage.example.com", store.DomainRedirectPermanent); err != nil {
		t.Fatal(err)
	}
	if rec := apply(trafficpolicy.PresetServeBoth); rec.Code != http.StatusOK {
		t.Fatalf("serve both status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if rows, err := db.ListDomainRedirects(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("redirects = %+v, %v", rows, err)
	}
}

type failingRedirectList struct{ DomainRedirectStore }

func (failingRedirectList) ListDomainRedirects(context.Context) ([]store.DomainRedirect, error) {
	return nil, errors.New("rows unavailable")
}

func TestHandleSetDomainRedirect_WildcardLoopUnroutedAndRowsError(t *testing.T) {
	rt, db := newTestRouter(t)
	seedAppWithDomains(t, db, "*.example.com")
	seedStageDomains(t, db, map[string][]string{"web": {"www.example.com"}})
	cookie := loginTestSession(t, rt, db)
	set := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/domains/*.example.com/redirect", `{"target_url":"https://www.example.com"}`))
		return rec.Code
	}
	if code := set(); code != http.StatusConflict {
		t.Errorf("inactive environment target status = %d, want 409", code)
	}
	rt.domainRedirect = failingRedirectList{rt.domainRedirect}
	if code := set(); code != http.StatusInternalServerError {
		t.Errorf("rows error status = %d, want 500", code)
	}
}
