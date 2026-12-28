package api

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// startSAMLLink begins a link from account settings and returns the request ID and both cookies.
func startSAMLLink(t *testing.T, h *samlHarness, session *http.Cookie) (string, *http.Cookie, *http.Cookie) {
	t.Helper()
	req := authedRequest(t, session, http.MethodPost, "/api/v1/auth/oauth/"+samlLinkPrefix+h.connID+"/link/start", "")
	req.TLS = &tls.ConnectionState{}
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("link start: %d %s", rec.Code, rec.Body)
	}
	var flow, binding *http.Cookie
	for _, c := range rec.Result().Cookies() {
		switch c.Name {
		case samlFlowCookie:
			flow = c
		case oauthBindingCookieName:
			binding = c
		}
	}
	if flow == nil || binding == nil {
		t.Fatal("link start set no flow cookies")
	}
	h.rt.samlFlows.mu.Lock()
	id := h.rt.samlFlows.pending[hashToken(flow.Value)].requestID
	h.rt.samlFlows.mu.Unlock()
	return id, flow, binding
}

func finishSAMLLink(t *testing.T, h *samlHarness, location string, session, binding *http.Cookie) string {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, location, nil)
	req.TLS = &tls.ConnectionState{}
	req.AddCookie(&http.Cookie{Name: session.Name, Value: session.Value}) //nolint:gosec // request cookie
	req.AddCookie(&http.Cookie{Name: binding.Name, Value: binding.Value}) //nolint:gosec // request cookie
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	return rec.Header().Get("Location")
}

func TestSAMLLinkFromSettingsThenSignIn(t *testing.T) {
	h := newSAMLHarness(t, map[string]any{"jit_provisioning": false})
	user := storeUserWithAbilitiesForTest(t, h.db, "ada@example.com", []string{"read"})
	session := providerSessionForTest(t, h.rt, user.ID)

	id, flow, binding := startSAMLLink(t, h, session)
	response := h.respond(id, "nid-ada", "ada@example.com")
	acs := h.post(flow, response)
	location := acs.Header().Get("Location")
	if acs.Code != http.StatusSeeOther || !strings.Contains(location, "/callback?state=") || sessionFrom(acs) != nil {
		t.Fatalf("acs: %d %q", acs.Code, location)
	}
	h.wantNoIdentity("nid-ada")
	if got := h.post(flow, response).Header().Get("Location"); got != "/login?oauth_error="+samlErrInvalidState {
		t.Fatalf("replayed response: %q", got)
	}
	want := "/settings/account?linked=saml%3A" + h.connID
	if got := finishSAMLLink(t, h, location, session, binding); got != want {
		t.Fatalf("callback: %q, want %q", got, want)
	}
	if got := finishSAMLLink(t, h, location, session, binding); got == want {
		t.Fatal("the link state was accepted twice")
	}
	id, signIn := h.start()
	wantSAMLSession(t, h, h.post(signIn, h.respond(id, "nid-ada", "ada@example.com")))
}

func TestSAMLLinkCallbackNeedsTheStartingSession(t *testing.T) {
	h := newSAMLHarness(t, nil)
	user := storeUserWithAbilitiesForTest(t, h.db, "ada@example.com", []string{"read"})
	other := storeUserWithAbilitiesForTest(t, h.db, "eve@example.com", []string{"read"})
	id, flow, binding := startSAMLLink(t, h, providerSessionForTest(t, h.rt, user.ID))
	location := h.post(flow, h.respond(id, "nid-ada", "ada@example.com")).Header().Get("Location")
	got := finishSAMLLink(t, h, location, providerSessionForTest(t, h.rt, other.ID), binding)
	if got != "/settings/account?link_error=invalid_state" {
		t.Fatalf("callback: %q", got)
	}
	h.wantNoIdentity("nid-ada")
}

func TestSAMLUnlinkKeepsTheLastWayIn(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-solo", "solo@example.com")))
	user, err := h.db.GetUserByEmail(context.Background(), "solo@example.com")
	if err != nil {
		t.Fatal(err)
	}
	session := providerSessionForTest(t, h.rt, user.ID)
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, authedRequest(t, session, http.MethodDelete, "/api/v1/auth/link/"+samlLinkPrefix+h.connID, ""))
	if rec.Code != http.StatusConflict {
		t.Fatalf("unlink last method: %d %s", rec.Code, rec.Body)
	}

	rec = httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, authedRequest(t, session, http.MethodGet, "/api/v1/auth/linked-accounts", ""))
	var list linkedAccountsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Linked) != 1 || list.Linked[0].Kind != linkKindSAML || list.Linked[0].CanUnlink {
		t.Fatalf("linked = %+v", list.Linked)
	}
}

func TestSSOEnforcementNamesUnlinkedAccounts(t *testing.T) {
	h := newSAMLHarness(t, nil)
	user := storeUserWithAbilitiesForTest(t, h.db, "dev@example.com", []string{"read"})
	enforce := map[string]any{"enforce_sso": true}
	rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", enforce)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dev@example.com") {
		t.Fatalf("enforce with an unlinked account: %d %s", rec.Code, rec.Body)
	}
	if s, err := h.db.GetSSOSettings(context.Background()); err != nil || s.EnforceSSO {
		t.Fatalf("enforcement written anyway: %+v %v", s, err)
	}
	if err := h.rt.linkSAML(context.Background(), user, h.libID(), "nid-dev"); err != nil {
		t.Fatal(err)
	}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", enforce); rec.Code != http.StatusOK {
		t.Fatalf("enforce once linked: %d %s", rec.Code, rec.Body)
	}
}

func TestSAMLBindOnlyForAccountsWithNoOtherSignIn(t *testing.T) {
	h := newSAMLHarness(t, map[string]any{"jit_provisioning": false})
	storeUserWithAbilitiesForTest(t, h.db, "scim@example.com", []string{"read"})
	hash := "not-a-real-hash"
	if err := h.db.CreateUser(context.Background(), store.User{ID: "user_pw", Email: "pw@example.com", PasswordHash: &hash, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/sso/saml/connections/" + h.connID + "/identities"
	if rec := h.admin2(http.MethodPost, path, map[string]any{"email": "pw@example.com", "name_id": "nid-pw"}); rec.Code != http.StatusConflict {
		t.Fatalf("bind a password account: %d %s", rec.Code, rec.Body)
	} else if !strings.Contains(rec.Body.String(), codeSSOBindRefused) {
		t.Fatalf("bind refusal has no code: %s", rec.Body)
	}
	lock := h.admin2(http.MethodPut, "/api/v1/sso/settings", map[string]any{"enforce_sso": true})
	var out ssoLockout
	if err := json.Unmarshal(lock.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(out.Bindable, "scim@example.com") || slices.Contains(out.Bindable, "pw@example.com") {
		t.Fatalf("bindable accounts: %v", out.Bindable)
	}
	if rec := h.admin2(http.MethodPost, path, map[string]any{"email": "scim@example.com", "name_id": "nid-scim"}); rec.Code != http.StatusNoContent {
		t.Fatalf("bind: %d %s", rec.Code, rec.Body)
	}
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-scim", "scim@example.com")))
}

func TestSAMLSignInHoldsTheAccountLock(t *testing.T) {
	h := newSAMLHarness(t, nil)
	ran := false
	samlPlannedHook = func() {
		ran = true
		if accountMutationMu.TryLock() {
			accountMutationMu.Unlock()
			t.Error("accountMutationMu is free between the plan and the library")
		}
	}
	t.Cleanup(func() { samlPlannedHook = nil })
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-lock", "lock@example.com")))
	if !ran {
		t.Fatal("hook did not run")
	}
}

func TestSAMLRefusedLinkedSignInDropsAMovedNameID(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-a", "a@example.com")))
	ctx := context.Background()
	engine, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-a")
	if err != nil || engine == "" {
		t.Fatalf("identity = %q %v", engine, err)
	}
	conn := store.SSOConnection{ID: h.connID, LibraryID: h.libID()}
	h.rt.samlUnlink(ctx, conn, samlPlan{expectEngine: engine, nameID: "nid-a", wasLinked: true})
	if got, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-a"); err != nil || got != engine {
		t.Fatalf("own link = %q %v, want it kept", got, err)
	}
	h.rt.samlUnlink(ctx, conn, samlPlan{expectEngine: "another-user", nameID: "nid-a", wasLinked: true})
	if got, err := h.rt.authEngine.SAMLIdentityUser(ctx, h.libID(), "nid-a"); err != nil || got != "" {
		t.Fatalf("moved link = %q %v, want it removed", got, err)
	}
}

func TestSSOEnforcementRefusesDroppingTheOnlyWayIn(t *testing.T) {
	h := newSAMLHarness(t, nil)
	user := storeUserWithAbilitiesForTest(t, h.db, "dev@example.com", []string{"read"})
	if err := h.rt.linkSAML(context.Background(), user, h.libID(), "nid-dev"); err != nil {
		t.Fatal(err)
	}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", map[string]any{"enforce_sso": true}); rec.Code != http.StatusOK {
		t.Fatalf("enforce: %d %s", rec.Code, rec.Body)
	}
	unlink := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(unlink, authedRequest(t, providerSessionForTest(t, h.rt, user.ID), http.MethodDelete, "/api/v1/auth/link/"+samlLinkPrefix+h.connID, ""))
	if unlink.Code != http.StatusConflict || !strings.Contains(unlink.Body.String(), linkBlockedSSORequired) {
		t.Fatalf("unlink under enforcement: %d %s", unlink.Code, unlink.Body)
	}
	path := "/api/v1/sso/saml/connections/" + h.connID
	off := map[string]any{"name": "Okta", "enabled": false, "allowed_domains": []string{"example.com"}}
	for _, rec := range []*httptest.ResponseRecorder{h.admin2(http.MethodPut, path, off), h.admin2(http.MethodDelete, path, nil)} {
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dev@example.com") {
			t.Fatalf("drop the only connection: %d %s", rec.Code, rec.Body)
		}
	}
	if c, err := h.db.GetSSOConnection(context.Background(), h.connID); err != nil || !c.Enabled {
		t.Fatalf("connection changed anyway: %+v %v", c, err)
	}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", map[string]any{"enforce_sso": false}); rec.Code != http.StatusOK {
		t.Fatalf("enforce off: %d %s", rec.Code, rec.Body)
	}
	if rec := h.admin2(http.MethodDelete, path, nil); rec.Code != http.StatusNoContent {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
}

func TestSSOEnforcementRefusesDisablingTheOnlyProvider(t *testing.T) {
	h := newSAMLHarness(t, nil)
	activateOAuthForTest(h.rt)
	ctx := context.Background()
	on := map[string]any{"enabled": true, "client_id": "id", "client_secret": "s"}
	if rec := h.admin2(http.MethodPut, "/api/v1/settings/oauth/google", on); rec.Code != http.StatusOK {
		t.Fatalf("enable provider: %d %s", rec.Code, rec.Body)
	}
	user := storeUserWithAbilitiesForTest(t, h.db, "dev@example.com", []string{"read"})
	if err := h.db.SaveOAuthIdentity(ctx, store.OAuthIdentity{ID: "oi_dev", UserID: user.ID, Provider: "google", ProviderUserID: "sub-dev", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", map[string]any{"enforce_sso": true}); rec.Code != http.StatusOK {
		t.Fatalf("enforce: %d %s", rec.Code, rec.Body)
	}
	rec := h.admin2(http.MethodPut, "/api/v1/settings/oauth/google", map[string]any{"enabled": false, "client_id": "id"})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dev@example.com") {
		t.Fatalf("disable the only provider: %d %s", rec.Code, rec.Body)
	}
}

func TestSAMLBindSeesLibraryOAuthAccounts(t *testing.T) {
	h := newSAMLHarness(t, map[string]any{"jit_provisioning": false})
	ctx := context.Background()
	user := storeUserWithAbilitiesForTest(t, h.db, "lib@example.com", []string{"read"})
	engine, err := h.rt.libSessions.SyncUser(ctx, toLibUser(user))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := h.db.ExecContext(ctx, `INSERT INTO theauth_oauth_accounts (id, user_id, provider, provider_user_id, access_token_enc, created_at, updated_at)
		VALUES ('oa_lib', ?, 'google', 'sub-lib', x'00', 1, 1)`, engine); err != nil {
		t.Fatal(err)
	}
	rec := h.admin2(http.MethodPost, "/api/v1/sso/saml/connections/"+h.connID+"/identities", map[string]any{"email": "lib@example.com", "name_id": "nid-lib"})
	if rec.Code != http.StatusConflict {
		t.Fatalf("bind an account with a library sign-in: %d %s", rec.Code, rec.Body)
	}
}

func TestSSOEnforcementRefusesNarrowingDomains(t *testing.T) {
	h := newSAMLHarness(t, nil)
	activateOAuthForTest(h.rt)
	ctx := context.Background()
	on := map[string]any{"enabled": true, "client_id": "id", "client_secret": "s"}
	if rec := h.admin2(http.MethodPut, "/api/v1/settings/oauth/google", on); rec.Code != http.StatusOK {
		t.Fatalf("enable provider: %d %s", rec.Code, rec.Body)
	}
	saml := storeUserWithAbilitiesForTest(t, h.db, "dev@example.com", []string{"read"})
	if err := h.rt.linkSAML(ctx, saml, h.libID(), "nid-dev"); err != nil {
		t.Fatal(err)
	}
	oauth := storeUserWithAbilitiesForTest(t, h.db, "ops@example.org", []string{"read"})
	if err := h.db.SaveOAuthIdentity(ctx, store.OAuthIdentity{ID: "oi_ops", UserID: oauth.ID, Provider: "google", ProviderUserID: "sub-ops", CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/settings", map[string]any{"enforce_sso": true}); rec.Code != http.StatusOK {
		t.Fatalf("enforce: %d %s", rec.Code, rec.Body)
	}
	narrowed := map[string]any{"name": "Okta", "enabled": true, "allowed_domains": []string{"other.test"},
		"idp_entity_id": samlTestIDP, "idp_sso_url": samlTestIDPSSO, "idp_certificates": h.idp.CertPEM()}
	rec := h.admin2(http.MethodPut, "/api/v1/sso/saml/connections/"+h.connID, narrowed)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "dev@example.com") {
		t.Fatalf("narrow saml domains: %d %s", rec.Code, rec.Body)
	}
	policy := map[string]any{"allowed_domains": []string{"example.net"}}
	rec = h.admin2(http.MethodPut, "/api/v1/sso/oidc/google", policy)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "ops@example.org") {
		t.Fatalf("narrow oauth domains: %d %s", rec.Code, rec.Body)
	}
	policy = map[string]any{"allowed_domains": []string{"example.org"}}
	if rec := h.admin2(http.MethodPut, "/api/v1/sso/oidc/google", policy); rec.Code != http.StatusOK {
		t.Fatalf("narrowing that keeps everyone: %d %s", rec.Code, rec.Body)
	}
}
