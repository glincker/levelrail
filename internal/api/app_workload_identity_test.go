package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/oidc"
)

func TestAppWorkloadIdentityRoundTrip(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.SetOIDCManager(fakeOIDCJWKS{jwks: oidc.JWKS{}}, "https://cp.example.com", 0)
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	do := func(method, body string) (int, string) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/apps/web/identity", body))
		return rec.Code, rec.Body.String()
	}
	if code, body := do(http.MethodPut, `{"enabled":true}`); code != http.StatusBadRequest {
		t.Fatalf("enable without audience: status %d, body %s", code, body)
	}
	if code, body := do(http.MethodPut, `{"audiences":["sts.amazonaws.com","sts.amazonaws.com"],"enabled":true}`); code != http.StatusOK {
		t.Fatalf("put: status %d, body %s", code, body)
	}
	code, body := do(http.MethodGet, "")
	if code != http.StatusOK {
		t.Fatalf("get: status %d, body %s", code, body)
	}
	var got workloadIdentityResource
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Enabled || len(got.Audiences) != 1 || got.Audiences[0] != "sts.amazonaws.com" {
		t.Errorf("round trip lost data: %+v", got)
	}
	if got.IssuerURL != "https://cp.example.com" || len(got.Trust) != 4 {
		t.Errorf("issuer or trust snippets missing: %+v", got)
	}
	if strings.Contains(body, "eyJ") || strings.Contains(body, `"token"`) {
		t.Errorf("response must never carry a token: %s", body)
	}
}
