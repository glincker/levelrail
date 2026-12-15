package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const testZone = "0123456789abcdef0123456789abcdef"

func cfGrant(scope string, exp *time.Time, actions ...string) store.CloudflareGrant {
	return store.CloudflareGrant{Scope: scope, Actions: actions, ExpiresAt: exp}
}

func mustScope(t *testing.T, s string) store.CloudflareScope {
	t.Helper()
	sc, err := store.ParseCloudflareScope(s)
	if err != nil {
		t.Fatal(err)
	}
	return sc
}

func TestCloudflareAuthzTable(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	past := now.Add(-time.Minute)
	zoneDNS := "zone:" + testZone + "/area:dns"
	tests := []struct {
		name    string
		in      cloudflareAuthzInput
		allowed bool
		hidden  bool
		denied  bool
	}{
		{"deny beats root", cloudflareAuthzInput{Action: store.CloudflareActionView, Denied: true, Root: true}, false, false, true},
		{"deny beats grants", cloudflareAuthzInput{Action: store.CloudflareActionView, Denied: true, Grants: []store.CloudflareGrant{cfGrant("account", nil, store.CloudflareActionView)}}, false, false, true},
		{"root allowed", cloudflareAuthzInput{Action: store.CloudflareActionDNSWrite, Scope: mustScope(t, zoneDNS), Root: true}, true, false, false},
		{"account grant covers zone area", cloudflareAuthzInput{Action: store.CloudflareActionDNSWrite, Scope: mustScope(t, zoneDNS), Grants: []store.CloudflareGrant{cfGrant("account", nil, store.CloudflareActionDNSWrite)}}, true, false, false},
		{"zone grant covers area", cloudflareAuthzInput{Action: store.CloudflareActionView, Scope: mustScope(t, zoneDNS), Grants: []store.CloudflareGrant{cfGrant("zone:"+testZone, nil, store.CloudflareActionView)}}, true, false, false},
		{"area grant does not cover zone", cloudflareAuthzInput{Action: store.CloudflareActionView, Scope: mustScope(t, "zone:"+testZone), Grants: []store.CloudflareGrant{cfGrant(zoneDNS, nil, store.CloudflareActionView)}}, false, true, false},
		{"other zone is hidden", cloudflareAuthzInput{Action: store.CloudflareActionView, Scope: mustScope(t, "zone:ffffffffffffffffffffffffffffffff/area:dns"), Grants: []store.CloudflareGrant{cfGrant("zone:"+testZone, nil, store.CloudflareActionView)}}, false, true, false},
		{"expired grant ignored", cloudflareAuthzInput{Action: store.CloudflareActionView, Scope: mustScope(t, "account"), Grants: []store.CloudflareGrant{cfGrant("account", &past, store.CloudflareActionView)}}, false, true, false},
		{"standing without action is 403 not 404", cloudflareAuthzInput{Action: store.CloudflareActionDNSWrite, Scope: mustScope(t, zoneDNS), Grants: []store.CloudflareGrant{cfGrant("account", nil, store.CloudflareActionView)}}, false, false, false},
		{"never grantable needs root", cloudflareAuthzInput{Action: store.CloudflareActionTokensManage, Scope: mustScope(t, "account"), Grants: []store.CloudflareGrant{cfGrant("account", nil, store.CloudflareActionTokensManage)}}, false, false, false},
		{"registrar needs root", cloudflareAuthzInput{Action: store.CloudflareActionRegistrar, Scope: mustScope(t, "account"), Root: true}, true, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Now = now
			got := authorizeCloudflare(tc.in)
			if got.Allowed != tc.allowed || got.Hidden != tc.hidden || got.Denied != tc.denied {
				t.Errorf("got %+v, want allowed=%v hidden=%v denied=%v", got, tc.allowed, tc.hidden, tc.denied)
			}
		})
	}
}

func TestCloudflareAuthzGrantNoEscalation(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	share := cfGrant("account", nil, store.CloudflareActionShare, store.CloudflareActionView)
	acct := mustScope(t, "account")
	tests := []struct {
		name    string
		in      cloudflareGrantRequest
		wantErr bool
	}{
		{"root grants anything grantable", cloudflareGrantRequest{Root: true, Scope: acct, Actions: []string{store.CloudflareActionDNSWrite}}, false},
		{"root cannot grant never grantable", cloudflareGrantRequest{Root: true, Scope: acct, Actions: []string{store.CloudflareActionTokensManage}}, true},
		{"subset passes", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView}, GrantorGrants: []store.CloudflareGrant{share}}, false},
		{"cannot pass on a missing action", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionDNSWrite}, GrantorGrants: []store.CloudflareGrant{share}}, true},
		{"needs share", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView}, GrantorGrants: []store.CloudflareGrant{cfGrant("account", nil, store.CloudflareActionView)}}, true},
		{"zone share cannot widen to account", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView},
			GrantorGrants: []store.CloudflareGrant{cfGrant("zone:"+testZone, nil, store.CloudflareActionShare, store.CloudflareActionView)}}, true},
		{"unbounded grant without share does not lift the bound", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView}, GrantorGrants: []store.CloudflareGrant{
			cfGrant("account", &later, store.CloudflareActionShare, store.CloudflareActionView), cfGrant("account", nil, store.CloudflareActionView)}}, true},
		{"share and action must sit in one grant", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView}, GrantorGrants: []store.CloudflareGrant{
			cfGrant("account", &later, store.CloudflareActionShare), cfGrant("account", nil, store.CloudflareActionView)}}, true},
		{"bound is per action", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView, store.CloudflareActionDNSWrite}, ExpiresAt: &later, GrantorGrants: []store.CloudflareGrant{
			cfGrant("account", nil, store.CloudflareActionShare, store.CloudflareActionView), cfGrant("account", &later, store.CloudflareActionShare, store.CloudflareActionDNSWrite)}}, false},
		{"cannot outlive grantor", cloudflareGrantRequest{Scope: acct, Actions: []string{store.CloudflareActionView},
			GrantorGrants: []store.CloudflareGrant{cfGrant("account", &later, store.CloudflareActionShare, store.CloudflareActionView)}}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			tc.in.Now = now
			if err := authorizeCloudflareGrant(tc.in); (err != nil) != tc.wantErr {
				t.Errorf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}

func TestCloudflareGrantHandlerNoEscalation(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "sharer", Email: "sharer@x.test", DisplayName: "sharer", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_seed", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account",
		Actions: []string{store.CloudflareActionShare, store.CloudflareActionView}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, rt, "sharer")
	post := func(actions string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		body := `{"team_id":"` + store.DefaultTeamID + `","scope":"zone:` + testZone + `","actions":[` + actions + `],"dry_run":true}`
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/cloudflare/grants", body))
		return rec
	}
	if rec := post(`"cloudflare.dns.write"`); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "no_escalation") {
		t.Fatalf("escalation: status %d body %s", rec.Code, rec.Body.String())
	}
	if rec := post(`"cloudflare.tokens.manage"`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "action_not_grantable") {
		t.Fatalf("never grantable: status %d body %s", rec.Code, rec.Body.String())
	}
	if rec := post(`"cloudflare.view"`); rec.Code != http.StatusOK {
		t.Fatalf("held action dry run: status %d body %s", rec.Code, rec.Body.String())
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/cloudflare/grants/me", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"root":false`) {
		t.Fatalf("me: status %d body %s", rec.Code, rec.Body.String())
	}
}

func TestCloudflareZoneWriteVerdict(t *testing.T) {
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	otherZone := "ffffffffffffffffffffffffffffffff"
	dnsOnZone := cfGrant("zone:"+testZone+"/area:dns", nil, store.CloudflareActionDNSWrite)
	tests := []struct {
		name   string
		root   bool
		grants []store.CloudflareGrant
		zones  []string
		denied string
		want   string
	}{
		{"root passes", true, nil, []string{testZone}, "", ""},
		{"root denied by policy", true, nil, []string{testZone}, testZone, "denied"},
		{"tunnels grant alone has no dns standing", false, []store.CloudflareGrant{cfGrant("account/area:tunnels", nil, store.CloudflareActionTunnelsWrite)}, []string{testZone}, "", "missing"},
		{"dns grant on the zone passes", false, []store.CloudflareGrant{dnsOnZone}, []string{testZone}, "", ""},
		{"every zone needs the grant", false, []store.CloudflareGrant{dnsOnZone}, []string{testZone, otherZone}, "", "missing"},
		{"deny on one zone wins", false, []store.CloudflareGrant{cfGrant("account", nil, store.CloudflareActionDNSWrite)}, []string{testZone, otherZone}, otherZone, "denied"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := cloudflareZoneWriteVerdict(tc.zones, tc.root, tc.grants, now, func(z string) bool { return z == tc.denied })
			if got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCloudflareGrantDeleteNeedsNoEscalation(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "sharer", Email: "sharer@x.test", DisplayName: "sharer", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	seed := func(id, scope string, actions ...string) {
		t.Helper()
		if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: id, OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: scope, Actions: actions, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	seed("cfg_seed", "account", store.CloudflareActionShare, store.CloudflareActionView)
	seed("cfg_dns", "zone:"+testZone, store.CloudflareActionDNSWrite)
	cookie := sessionCookieForTest(t, rt, "sharer")
	del := func(id string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/cloudflare/grants/"+id, ""))
		return rec.Code
	}
	if code := del("cfg_dns"); code != http.StatusForbidden {
		t.Fatalf("deleting a grant with actions the caller lacks: status %d", code)
	}
	if rows, _ := db.ListCloudflareGrants(ctx, store.DefaultTeamID, "", "zone:"+testZone); len(rows) != 1 {
		t.Fatalf("grant was deleted: %d rows", len(rows))
	}
}

func TestCloudflareOwnerDenyReachesToken(t *testing.T) {
	certsFakeCloudflare(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_tok", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account",
		Actions: []string{store.CloudflareActionEdgeWrite}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	const plain = "owner-deny-token"
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_owner", Name: "t", TokenHash: hashToken(plain),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	put := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPut, "/api/v1/cloudflare/zones/"+testZone+"/ssl-mode", `{"mode":"strict","dry_run":true}`, plain))
		return rec.Code
	}
	if code := put(); code != http.StatusOK {
		t.Fatalf("token before deny = %d", code)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_owner_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_owner_deny", "pol_owner_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if code := put(); code != http.StatusForbidden {
		t.Fatalf("token under an owner Deny = %d, want 403", code)
	}
}

func TestCloudflareGrantPatchStripsAndExpiry(t *testing.T) {
	rt, db := newTestRouter(t)
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "sharer", Email: "sharer@x.test", DisplayName: "sharer", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	exp := time.Now().Add(48 * time.Hour).UTC().Truncate(time.Second)
	seed := func(id, scope string, e *time.Time, actions ...string) {
		t.Helper()
		if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: id, OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: scope, Actions: actions, ExpiresAt: e, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
			t.Fatal(err)
		}
	}
	seed("cfg_seed", "account", nil, store.CloudflareActionShare, store.CloudflareActionView)
	seed("cfg_dns", "zone:"+testZone, nil, store.CloudflareActionDNSWrite)
	seed("cfg_exp", "account/area:tunnels", &exp, store.CloudflareActionView)
	patch := func(cookie *http.Cookie, id, body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPatch, "/api/v1/cloudflare/grants/"+id, body))
		return rec.Code
	}
	if code := patch(sessionCookieForTest(t, rt, "sharer"), "cfg_dns", `{"actions":["cloudflare.view"]}`); code != http.StatusForbidden {
		t.Fatalf("stripping actions the editor lacks = %d, want 403", code)
	}
	admin := loginTestSession(t, rt, db)
	if code := patch(admin, "cfg_exp", `{"actions":["cloudflare.view"]}`); code != http.StatusOK {
		t.Fatalf("omitted expires_at = %d", code)
	}
	if g, _ := db.GetCloudflareGrant(ctx, store.DefaultTeamID, "cfg_exp"); g.ExpiresAt == nil {
		t.Fatal("an omitted expires_at must keep the stored expiry")
	}
	if code := patch(admin, "cfg_exp", `{"expires_at":null}`); code != http.StatusOK {
		t.Fatalf("null expires_at = %d", code)
	}
	if g, _ := db.GetCloudflareGrant(ctx, store.DefaultTeamID, "cfg_exp"); g.ExpiresAt != nil {
		t.Fatal("expires_at null must clear the expiry")
	}
}

// An owner Deny must reach the same write through a session link, not only through the token itself.
func TestCloudflareOwnerDenyReachesSessionLink(t *testing.T) {
	certsFakeCloudflare(t)
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	bootstrapTestAdmin(t, db)
	ctx := context.Background()
	if err := db.CreateUser(ctx, store.User{ID: "member", Email: "member@x.test", DisplayName: "member", Abilities: []string{"read", "write:sensitive"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if err := db.CreateCloudflareGrant(ctx, store.CloudflareGrant{ID: "cfg_link", OrgID: store.DefaultTeamID, TeamID: store.DefaultTeamID, Scope: "account",
		Actions: []string{store.CloudflareActionEdgeWrite}, CreatedBy: "seed", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := rt.tokens.SaveAPIToken(ctx, store.APIToken{ID: "tok_link", Name: "t", TokenHash: hashToken("link-token"),
		Abilities: []string{AbilityRead, AbilityWriteSensitive}, OwnerUserID: "member"}); err != nil {
		t.Fatal(err)
	}
	tok, err := rt.sessions.createPinned("tok_link", []string{AbilityRead, AbilityWriteSensitive}, "link")
	if err != nil {
		t.Fatal(err)
	}
	link := &http.Cookie{Name: sessionCookieName, Value: tok, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	put := func() int {
		return doPolicy(t, rt, link, http.MethodPut, "/api/v1/cloudflare/zones/"+testZone+"/ssl-mode", `{"mode":"strict","dry_run":true}`).Code
	}
	if code := put(); code != http.StatusOK {
		t.Fatalf("session link before deny = %d", code)
	}
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_link_deny", Name: "deny", Document: `{"Statement":[{"Effect":"Deny","Action":["write:sensitive"],"Resource":["cloudflare:account/zone:` + testZone + `"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_link_deny", "pol_link_deny", store.PrincipalTypeUser, "member"); err != nil {
		t.Fatal(err)
	}
	if code := put(); code != http.StatusForbidden {
		t.Fatalf("session link under an owner zone Deny = %d, want 403", code)
	}
}

func TestCloudflareSessionWithoutAbilityGets403BeforeZoneValidation(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.cloudflareHub = consoleHubFake{}
	bootstrapTestAdmin(t, db)
	if err := db.CreateUser(context.Background(), store.User{ID: "viewer", Email: "viewer@x.test", DisplayName: "viewer", Abilities: []string{"read"}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	cookie := sessionCookieForTest(t, rt, "viewer")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/cloudflare/zones/not-a-zone-id/dns", `{}`))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("read-only session on a zone write with a non-hex zone = %d %s, want 403", rec.Code, rec.Body.String())
	}
}
