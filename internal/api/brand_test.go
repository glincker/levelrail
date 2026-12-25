package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/brand"
)

func TestHandleBrand_PublicNoAuthRequired(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)

	req := httptest.NewRequest(http.MethodGet, "/api/v1/brand", nil)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d; body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}

	var got brand.Brand
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	want := testBrand()
	if got.Name != want.Name || got.BinaryName != want.BinaryName {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

// Copied commands name the server's domain, but only signed-in callers are told what it is.
func TestDashboardAddressIsForSignedInCallers(t *testing.T) {
	t.Setenv(envDashboardURL, "")
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	advertised := func(want string) {
		t.Helper()
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/settings/dashboard-url", ""))
		var got dashboardURLResource
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.EffectiveURL != want {
			t.Errorf("address = %d %s, want %q", rec.Code, rec.Body.String(), want)
		}
	}
	advertised("")
	s, err := db.GetIngressSettings(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	s.PrimaryDomain, s.ACMEEnabled = "primary.example.com", true
	if err := db.UpdateIngressSettings(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	advertised("https://primary.example.com")
	if err := db.SetDashboardURL(t.Context(), "https://dash.example.com/"); err != nil {
		t.Fatal(err)
	}
	advertised("https://dash.example.com")

	for path, method := range map[string]string{
		"/api/v1/brand": http.MethodGet, "/api/v1/auth/device/start": http.MethodPost, "/api/v1/settings/dashboard-url": http.MethodGet,
	} {
		req := httptest.NewRequest(method, path, strings.NewReader(`{}`))
		req.Host = "203.0.113.9:8080"
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if strings.Contains(rec.Body.String(), "example.com") {
			t.Errorf("%s tells anybody the domain: %s", path, rec.Body.String())
		}
	}
}
