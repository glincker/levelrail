package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestClientVersionGate(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	call := func(path, clientVersion string) *httptest.ResponseRecorder {
		req := authedRequest(t, cookie, http.MethodGet, path, "")
		if clientVersion != "" {
			req.Header.Set(headerClientVersion, clientVersion)
		}
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	t.Setenv(envMinClientVer, "2.1.0")

	if rec := call("/api/v1/apps", "2.0.9"); rec.Code != http.StatusUpgradeRequired || !strings.Contains(rec.Body.String(), errCodeClientTooOld) {
		t.Fatalf("old client = %d %s, want 426", rec.Code, rec.Body.String())
	}
	for _, v := range []string{"", "2.1.0", "3.0.0", "dev", "junk"} {
		if rec := call("/api/v1/apps", v); rec.Code != http.StatusOK {
			t.Errorf("client %q = %d, want 200", v, rec.Code)
		}
	}

	rec := call("/api/v1/client-capabilities", "1.0.0")
	var got clientCapabilitiesResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.MinimumClient != "2.1.0" || got.APIVersion != clientAPIVersion {
		t.Fatalf("capabilities = %d %s", rec.Code, rec.Body.String())
	}

	anon := httptest.NewRecorder()
	rt.Handler().ServeHTTP(anon, httptest.NewRequest(http.MethodGet, "/api/v1/client-capabilities", nil))
	if anon.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous capabilities = %d, want 401", anon.Code)
	}
}
