package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/glincker/levelrail/internal/authengine"
	"github.com/glincker/levelrail/internal/experimental"
	"github.com/glincker/levelrail/internal/store"
)

const linkStartPath = "/api/v1/auth/oauth/google/link/start"

// providerSessionForTest is a session that a provider sign-in just opened.
func providerSessionForTest(t *testing.T, rt *Router, userID string) *http.Cookie {
	t.Helper()
	c := sessionCookieForTest(t, rt, userID)
	sid, ok := rt.libSessions.SessionIDFor(context.Background(), c.Value)
	if !ok {
		t.Fatal("session has no id")
	}
	if err := rt.accessPolicy.SetSessionMethod(context.Background(), sid, userID, signInMethodOAuth, time.Now()); err != nil {
		t.Fatal(err)
	}
	return c
}

func linkCallbackRequest(state string, session *http.Cookie) *http.Request {
	req := oauthCallbackRequest(state)
	if session != nil {
		req.AddCookie(session)
	}
	return req
}

// activeOAuth is the router's engine with provider sign-in reported as running.
type activeOAuth struct{ *authengine.Engine }

func (activeOAuth) OAuthEnabled() bool { return true }

func activateOAuthForTest(rt *Router) { rt.authLibOAuth = activeOAuth{rt.authEngine} }

// hookedOAuthClient runs hook while the provider is answering.
type hookedOAuthClient struct {
	*fakeOAuthClient
	hook func()
}

func (c hookedOAuthClient) FetchUserInfo(ctx context.Context, tok *oauth2.Token) (oauthUserInfo, error) {
	c.hook()
	return c.fakeOAuthClient.FetchUserInfo(ctx, tok)
}

func linkCodeHarness(t *testing.T) *codeHarness {
	t.Helper()
	h := newCodeHarness(t, false)
	activateOAuthForTest(h.rt)
	enableOAuthProviderForTest(t, h.rt)
	h.rt.oauthClientFactory = func(string, store.OAuthProviderSettings, string, string) (oauthProviderClient, error) {
		return &fakeOAuthClient{userInfo: oauthUserInfo{ProviderUserID: "ext-1", Email: "me@provider.test"}}, nil
	}
	return h
}

func grantLinkStepUp(t *testing.T, h *codeHarness, session *http.Cookie) {
	t.Helper()
	body := `{"password":"` + codeTestPassword + `","action":"manage","app":"` + linkStepUpApp + `"}`
	if rec := h.send(http.MethodPost, "/api/v1/auth/step-up", body, "", session); rec.Code != http.StatusOK {
		t.Fatalf("step-up status = %d: %s", rec.Code, rec.Body.String())
	}
}

func countLinkAudit(t *testing.T, h *codeHarness, action, detail string) int {
	t.Helper()
	var n int
	if err := h.db.QueryRowContext(context.Background(), `SELECT COUNT(*) FROM audit_log WHERE action = ? AND detail = ?`, action, detail).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestLinkStart_NeedsAFreshProofEachTime(t *testing.T) {
	h := linkCodeHarness(t)
	own := h.userSession()
	if rec := h.send(http.MethodPost, linkStartPath, "", "", own); rec.Code != http.StatusForbidden {
		t.Fatalf("no proof status = %d, want 403", rec.Code)
	}
	grantLinkStepUp(t, h, own)
	if rec := h.send(http.MethodPost, linkStartPath, "", "", own); rec.Code != http.StatusOK {
		t.Fatalf("with grant status = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := h.send(http.MethodPost, linkStartPath, "", "", own); rec.Code != http.StatusForbidden {
		t.Fatalf("reused grant status = %d, want 403", rec.Code)
	}
}

func TestLinkStart_GetStartsNothing(t *testing.T) {
	h := linkCodeHarness(t)
	rec := h.send(http.MethodGet, linkStartPath, "", "", h.userSession())
	if got := rec.Header().Get("Location"); rec.Code != http.StatusFound || got != "/settings/account?link=google" {
		t.Fatalf("status = %d location = %q", rec.Code, got)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == oauthBindingCookieName {
			t.Fatal("GET link start began a flow")
		}
	}
}

func TestLinkCallback_BoundToTheStartingSession(t *testing.T) {
	h := linkCodeHarness(t)
	own, second := h.userSession(), h.userSession()
	start := func() string {
		grantLinkStepUp(t, h, own)
		return startOAuthFlow(t, h.rt, linkStartPath, own)
	}
	run := func(state string, session *http.Cookie) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.rt.Handler().ServeHTTP(rec, linkCallbackRequest(state, session))
		return rec
	}
	if got := run(start(), second).Header().Get("Location"); got != "/settings/account?link_error=invalid_state" {
		t.Fatalf("other session location = %q", got)
	}
	if got := run(start(), nil).Header().Get("Location"); got != "/login?oauth_error=invalid_state" {
		t.Fatalf("no session location = %q", got)
	}
	if ids, _ := h.db.ListOAuthIdentitiesForUser(context.Background(), h.user.ID); len(ids) != 0 {
		t.Fatalf("identities = %d, want none", len(ids))
	}

	rec := run(start(), own)
	if got := rec.Header().Get("Location"); got != "/settings/account?linked=google" {
		t.Fatalf("location = %q", got)
	}
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			t.Fatal("link issued a session")
		}
	}
	if n := countLinkAudit(t, h, accountEventProviderLinked, "google"); n != 1 {
		t.Fatalf("linked audit rows = %d, want 1", n)
	}
	list := h.send(http.MethodGet, "/api/v1/auth/linked-accounts", "", "", own)
	if body := list.Body.String(); !strings.Contains(body, "me@provider.test") || strings.Contains(body, "ext-1") {
		t.Fatalf("list = %d %s", list.Code, body)
	}
}

func TestUnlink_AnotherDisabledProviderIsNoWayIn(t *testing.T) {
	h := linkCodeHarness(t)
	ctx := context.Background()
	u := store.User{ID: "user_guard", Email: "guard@example.com", DisplayName: "G", Abilities: []string{AbilityRead}, CreatedAt: time.Now()}
	if err := h.db.CreateUser(ctx, u); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{store.OAuthProviderGoogle, store.OAuthProviderGitHub} {
		if err := h.db.SaveOAuthIdentity(ctx, store.OAuthIdentity{ID: "oi_" + p, UserID: u.ID, Provider: p, ProviderUserID: "g-" + p, CreatedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	own := providerSessionForTest(t, h.rt, u.ID)
	// GitHub was never turned on, so dropping Google would leave nothing usable.
	rec := h.send(http.MethodDelete, "/api/v1/auth/link/google", "", "", own)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), codeLastSignInMethod) {
		t.Fatalf("status = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if rec := h.send(http.MethodDelete, "/api/v1/auth/link/github", "", "", own); rec.Code != http.StatusNoContent {
		t.Fatalf("unlink disabled provider status = %d: %s", rec.Code, rec.Body.String())
	}
	if n := countLinkAudit(t, h, accountEventProviderUnlinked, "github"); n != 1 {
		t.Fatalf("unlinked audit rows = %d, want 1", n)
	}
}

func TestLinkCallback_RechecksTheSessionBeforeSaving(t *testing.T) {
	ctx := context.Background()
	tests := []struct {
		name string
		hook func(h *codeHarness, token string) error
	}{
		{"session revoked", func(h *codeHarness, token string) error { return h.rt.libSessions.RevokeChecked(ctx, token) }},
		{"account disabled", func(h *codeHarness, _ string) error { return h.rt.authEngine.DisableUser(ctx, h.user.ID) }},
		{"password change due", func(h *codeHarness, _ string) error {
			_, err := h.db.ExecContext(ctx, `UPDATE users SET password_change_due = 1 WHERE id = ?`, h.user.ID)
			return err
		}},
		{"must change password", func(h *codeHarness, _ string) error {
			return h.rt.authEngine.SetMustChangePassword(ctx, h.user.ID, true)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			h := linkCodeHarness(t)
			own := h.userSession()
			h.rt.oauthClientFactory = func(string, store.OAuthProviderSettings, string, string) (oauthProviderClient, error) {
				return hookedOAuthClient{
					fakeOAuthClient: &fakeOAuthClient{userInfo: oauthUserInfo{ProviderUserID: "ext-1", Email: "me@provider.test"}},
					hook: func() {
						if err := tt.hook(h, own.Value); err != nil {
							t.Errorf("hook: %v", err)
						}
					},
				}, nil
			}
			grantLinkStepUp(t, h, own)
			rec := httptest.NewRecorder()
			h.rt.Handler().ServeHTTP(rec, linkCallbackRequest(startOAuthFlow(t, h.rt, linkStartPath, own), own))
			if got := rec.Header().Get("Location"); got != "/settings/account?link_error=account_blocked" {
				t.Fatalf("location = %q, want account_blocked", got)
			}
			if ids, err := h.db.ListOAuthIdentitiesForUser(ctx, h.user.ID); err != nil || len(ids) != 0 {
				t.Fatalf("identities = %d, %v, want none", len(ids), err)
			}
		})
	}
}

func TestCanLinkOAuthProviderMatchesTheClientFactory(t *testing.T) {
	t.Parallel()
	for _, p := range store.OAuthProviders() {
		_, err := defaultOAuthClientFactory(p, store.OAuthProviderSettings{Provider: p}, "secret", "https://levelrail.example/callback")
		built := err == nil || !strings.Contains(err.Error(), "unknown oauth provider")
		if canLinkOAuthProvider(p) != built {
			t.Errorf("%s: linkable = %v, factory knows it = %v", p, canLinkOAuthProvider(p), built)
		}
	}
}

func TestLink_SignInOnlyProviderIsNotOffered(t *testing.T) {
	h := linkCodeHarness(t)
	own := h.userSession()
	if err := h.db.UpdateOAuthProviderSettings(context.Background(), store.OAuthProviderSettings{Provider: store.OAuthProviderGitLab, Enabled: true, ClientID: "id"}); err != nil {
		t.Fatal(err)
	}
	rec := h.send(http.MethodGet, "/api/v1/auth/linked-accounts", "", "", own)
	var list linkedAccountsResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	if len(list.Available) != 1 || list.Available[0].Provider != store.OAuthProviderGoogle {
		t.Fatalf("available = %+v, want google only", list.Available)
	}
	if rec := h.send(http.MethodPost, "/api/v1/auth/oauth/gitlab/link/start", "", "", own); rec.Code != http.StatusBadRequest {
		t.Fatalf("link start status = %d, want 400: %s", rec.Code, rec.Body.String())
	}
}

func TestUsableSAMLIdentitiesFollowTheFeatureFlag(t *testing.T) {
	h := newSAMLHarness(t, nil)
	id, flow := h.start()
	wantSAMLSession(t, h, h.post(flow, h.respond(id, "nid-ada", "ada@example.com")))
	ctx := context.Background()
	user, err := h.db.GetUserByEmail(ctx, "ada@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if n, err := h.rt.usableSAMLIdentities(ctx, user.ID); err != nil || n != 1 {
		t.Fatalf("flag on: %d, %v, want 1", n, err)
	}
	experimental.Set()
	t.Cleanup(func() { experimental.Set(experimental.All()...) })
	if n, err := h.rt.usableSAMLIdentities(ctx, user.ID); err != nil || n != 0 {
		t.Fatalf("flag off: %d, %v, want 0", n, err)
	}
}
