package api

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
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

	if err := db.CreateUser(t.Context(), store.User{ID: "tunneler", Email: "tunneler@x.test", DisplayName: "tunneler", Abilities: []string{AbilityRead, AbilityWriteSensitive}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(t.Context(), store.CloudflareGrant{ID: "cfg_tun", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account/area:tunnels",
		Actions: []string{store.CloudflareActionTunnelsWrite, store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	const grantee = "tunnel-grantee-token"
	if err := rt.tokens.SaveAPIToken(t.Context(), store.APIToken{ID: "tok_tun", Name: "t", TokenHash: hashToken(grantee),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "tunneler"}); err != nil {
		t.Fatal(err)
	}
	denied := accessReq(rt, http.MethodPut, path, `{"tunnel_id":"t-a","replace":true}`, grantee)
	if denied.Code != http.StatusForbidden || strings.Contains(denied.Body.String(), "step_up") || len(secrets.values) != 0 {
		t.Fatalf("tunnel write grantee %d: %s", denied.Code, denied.Body)
	}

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
