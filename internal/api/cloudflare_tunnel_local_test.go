package api

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestRunCloudflareTunnelHere(t *testing.T) {
	token := base64.StdEncoding.EncodeToString([]byte(`{"a":"acct","t":"t-a","s":"x"}`))
	fake := &fakeCFTunnels{tunnels: map[string]map[string]any{
		"t-a": {"id": "t-a", "name": "a", "status": "inactive", "created_at": "2026-01-01T00:00:00Z"},
		"t-b": {"id": "t-b", "name": "b", "status": "inactive", "created_at": "2026-01-01T00:00:00Z"},
	}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			_, _ = fmt.Fprintf(w, `{"success":true,"result":%q}`, token)
			return
		}
		fake.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	cloudflareConsoleBase = srv.URL
	t.Cleanup(func() { cloudflareConsoleBase = "" })

	rt, db := newTestRouter(t)
	rt.cloudflareHub = protectHubFake{}
	secrets := newFakeCloudflareTunnelSecrets()
	rt.cloudflareTunnelSecrets = secrets
	cookie := loginTestSession(t, rt, db)
	const path = "/api/v1/cloudflare/local-connector"

	rec := doPolicy(t, rt, cookie, http.MethodPut, path, `{"tunnel_id":"t-a"}`)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "step_up_required") || len(secrets.values) != 0 {
		t.Fatalf("without grant %d: %s", rec.Code, rec.Body)
	}

	userID, _ := rt.currentSessionUserID(authedRequest(t, cookie, http.MethodGet, "/", ""))
	rt.envProtect.grants.issue(cookie.Value, userID, stepUpActionHubCritical, hubProviderCloudflare, stepUpMethodPassword, time.Minute, time.Now())
	rec = doPolicy(t, rt, cookie, http.MethodPut, path, `{"tunnel_id":"t-a"}`)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), token) || len(secrets.values) != 1 {
		t.Fatalf("run here %d: %s", rec.Code, rec.Body)
	}
	settings, err := db.GetCloudflareTunnelSettings(t.Context())
	if err != nil || !settings.Enabled {
		t.Fatalf("settings %+v: %v", settings, err)
	}

	rec = doPolicy(t, rt, cookie, http.MethodPut, path, `{"tunnel_id":"t-b"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), cloudflareTunnelConnectorInUse) {
		t.Fatalf("other tunnel %d: %s", rec.Code, rec.Body)
	}
}
