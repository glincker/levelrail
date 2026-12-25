package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type linkHarness struct {
	*codeHarness
	admin string
}

func newLinkHarness(t *testing.T) linkHarness {
	t.Helper()
	h := newCodeHarness(t, false)
	h.rt.tokenRedeemRateLimit = nil
	users, err := h.db.ListUsers(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range users {
		if u.ID != h.user.ID {
			return linkHarness{codeHarness: h, admin: u.ID}
		}
	}
	t.Fatal("no admin user")
	return linkHarness{}
}

func (h linkHarness) mint(body string, c *http.Cookie) (*httptest.ResponseRecorder, loginLinkResponse) {
	h.t.Helper()
	rec := sessionRequest(h.rt, http.MethodPost, "/api/v1/auth/login-links", body, c)
	var out loginLinkResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func (h linkHarness) redeem(url, extra string) *httptest.ResponseRecorder {
	h.t.Helper()
	_, secret, ok := strings.Cut(url, "/login#link=")
	if !ok || secret == "" {
		h.t.Errorf("url = %q, want a fragment link", url)
	}
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login-links/redeem", strings.NewReader(`{"token":"`+secret+`"`+extra+`}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestLoginLink_ConcurrentRedeemOneWins(t *testing.T) {
	h := newLinkHarness(t)
	rec, link := h.mint(`{"user":"`+h.user.Email+`"}`, sessionCookieForTest(t, h.rt, h.admin))
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
	if p := h.redeem(link.URL, `,"preview":true`); p.Code != http.StatusOK || len(p.Result().Cookies()) != 0 {
		t.Fatalf("preview = %d: %s", p.Code, p.Body.String())
	}
	const n = 8
	results := make(chan *httptest.ResponseRecorder, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results <- h.redeem(link.URL, "")
		}()
	}
	wg.Wait()
	close(results)
	var won []*httptest.ResponseRecorder
	for r := range results {
		switch r.Code {
		case http.StatusOK:
			won = append(won, r)
		case http.StatusUnauthorized:
		default:
			t.Errorf("status = %d: %s", r.Code, r.Body.String())
		}
	}
	if len(won) != 1 {
		t.Fatalf("winners = %d, want 1", len(won))
	}
	if again, _ := h.mint(`{}`, sessionCookieFromRecorder(t, won[0])); again.Code != http.StatusForbidden {
		t.Fatalf("non-admin link session minted: %d", again.Code)
	}
}

func TestLoginLink_ExpiredRevokedAndDisabled(t *testing.T) {
	h := newLinkHarness(t)
	admin := sessionCookieForTest(t, h.rt, h.admin)
	_, expired := h.mint(`{}`, admin)
	if _, err := h.db.ExecContext(context.Background(), "UPDATE login_links SET expires_at = ? WHERE id = ?", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), expired.ID); err != nil {
		t.Fatal(err)
	}
	if rec := h.redeem(expired.URL, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("expired = %d: %s", rec.Code, rec.Body.String())
	}
	_, revoked := h.mint(`{"ttl_seconds":99999}`, admin)
	if revoked.ExpiresIn != 300 {
		t.Fatalf("ttl = %d, a request must only shorten it", revoked.ExpiresIn)
	}
	if rec := sessionRequest(h.rt, http.MethodDelete, "/api/v1/auth/login-links/"+revoked.ID, "", admin); rec.Code != http.StatusNoContent {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := h.redeem(revoked.URL, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("revoked = %d", rec.Code)
	}
	_, off := h.mint(`{}`, admin)
	t.Setenv("APP_AUTH_LOGIN_LINK_ENABLED", "false")
	if rec := h.redeem(off.URL, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("disabled redeem = %d", rec.Code)
	}
	if rec, _ := h.mint(`{}`, admin); rec.Code != http.StatusForbidden {
		t.Fatalf("disabled mint = %d", rec.Code)
	}
}

func TestLoginLink_MintPermissions(t *testing.T) {
	h := newLinkHarness(t)
	if rec, _ := h.mint(`{}`, h.userSession()); rec.Code != http.StatusForbidden {
		t.Errorf("non-admin = %d", rec.Code)
	}
	for name, tc := range map[string]struct {
		owner, agent string
		abilities    []string
		want         int
	}{
		"read only token":  {owner: h.admin, abilities: []string{AbilityRead}, want: http.StatusForbidden},
		"agent token":      {owner: h.admin, agent: "bot", abilities: []string{AbilityRoot}, want: http.StatusForbidden},
		"ownerless token":  {abilities: []string{AbilityRoot}, want: http.StatusForbidden},
		"non admin token":  {owner: h.user.ID, abilities: []string{AbilityRoot}, want: http.StatusForbidden},
		"admin root token": {owner: h.admin, abilities: []string{AbilityRoot}, want: http.StatusCreated},
	} {
		raw := ownedToken(t, h.db, tc.owner, "tok_"+strings.ReplaceAll(name, " ", "_"), tc.agent, tc.abilities)
		req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login-links", strings.NewReader(`{}`))
		req.Header.Set("Authorization", "Bearer "+raw)
		rec := httptest.NewRecorder()
		h.rt.Handler().ServeHTTP(rec, req)
		if rec.Code != tc.want {
			t.Errorf("%s = %d, want %d: %s", name, rec.Code, tc.want, rec.Body.String())
		}
	}
	_, mine := h.mint(`{}`, sessionCookieForTest(t, h.rt, h.admin))
	session := sessionCookieFromRecorder(t, h.redeem(mine.URL, ""))
	if rec, _ := h.mint(`{}`, session); rec.Code != http.StatusForbidden {
		t.Errorf("admin link session minted: %d", rec.Code)
	}
}

func (h linkHarness) seed(userID string, ttl time.Duration) (id, url string) {
	h.t.Helper()
	id, secret := "llk_"+userID, "seeded-"+userID
	if err := h.db.CreateLoginLink(context.Background(), store.LoginLink{
		ID: id, TokenHash: hashToken(secret), UserID: userID, MintedBy: h.admin,
		CreatedAt: time.Now(), ExpiresAt: time.Now().Add(ttl),
	}); err != nil {
		h.t.Fatal(err)
	}
	return id, "http://x/login#link=" + secret
}

func TestLoginLink_NeverAnotherRoot(t *testing.T) {
	h := newLinkHarness(t)
	if err := h.db.CreateUser(context.Background(), store.User{ID: "user_root2", Email: "root2@example.com",
		Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if rec, _ := h.mint(`{"user":"root2@example.com"}`, sessionCookieForTest(t, h.rt, h.admin)); rec.Code != http.StatusForbidden {
		t.Fatalf("mint for another root = %d: %s", rec.Code, rec.Body.String())
	}
	_, url := h.seed("user_root2", time.Minute)
	if rec := h.redeem(url, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("redeem for another root = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLoginLink_MustChangePasswordRefused(t *testing.T) {
	h := newLinkHarness(t)
	admin := sessionCookieForTest(t, h.rt, h.admin)
	_, link := h.mint(`{"user":"`+h.user.Email+`"}`, admin)
	if err := h.rt.authEngine.SetMustChangePassword(context.Background(), h.user.ID, true); err != nil {
		t.Fatal(err)
	}
	if rec := h.redeem(link.URL, ""); rec.Code != http.StatusUnauthorized {
		t.Fatalf("redeem = %d: %s", rec.Code, rec.Body.String())
	}
	if rec, _ := h.mint(`{"user":"`+h.user.Email+`"}`, admin); rec.Code != http.StatusForbidden {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLoginLink_SecondFactorStepRechecks(t *testing.T) {
	h := newLinkHarness(t)
	id, _ := h.seed(h.user.ID, time.Minute)
	pending := func() string {
		token, err := h.rt.mfaPending.createForLink(h.user.ID, id)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	verify := func(token string) *httptest.ResponseRecorder {
		return sessionRequest(h.rt, http.MethodPost, "/api/v1/auth/2fa/verify", `{"mfa_token":"`+token+`","code":"000000"}`, &http.Cookie{Name: "none", Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode})
	}
	if err := h.db.ClaimLoginLink(context.Background(), id, time.Now()); err != nil {
		t.Fatal(err)
	}
	dropped := pending()
	h.rt.revokeLoginLinks(context.Background(), h.user.ID)
	if _, ok := h.rt.mfaPending.lookup(dropped); ok {
		t.Fatal("revoke all kept the pending token")
	}
	if rec := verify(pending()); rec.Code != http.StatusUnauthorized || !strings.Contains(rec.Body.String(), msgLoginLinkInvalid) {
		t.Fatalf("revoked link verify = %d: %s", rec.Code, rec.Body.String())
	}
}

func TestLoginLink_PreviewNamesExpiryAndRole(t *testing.T) {
	h := newLinkHarness(t)
	_, url := h.seed(h.admin, time.Minute)
	rec := h.redeem(url, `,"preview":true`)
	var got loginLinkPreviewResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if until := time.Until(got.ExpiresAt); rec.Code != http.StatusOK || until <= 0 || until > time.Minute || got.Role != loginLinkRoleInstanceAdmin {
		t.Fatalf("preview = %d: %s", rec.Code, rec.Body.String())
	}
	_, gone := h.seed(h.user.ID, -time.Minute)
	rec = h.redeem(gone, `,"preview":true`)
	if body := rec.Body.String(); rec.Code != http.StatusUnauthorized || strings.Contains(body, "role") || strings.Contains(body, "expires_at") {
		t.Fatalf("expired preview = %d: %s", rec.Code, body)
	}
}

func TestLoginLink_ClaimRefusesExpired(t *testing.T) {
	h := newLinkHarness(t)
	id, _ := h.seed(h.user.ID, time.Minute)
	ctx := context.Background()
	if err := h.db.ClaimLoginLink(ctx, id, time.Now().Add(time.Hour)); err == nil {
		t.Fatal("claimed an expired link")
	}
	if err := h.db.ClaimLoginLink(ctx, id, time.Now()); err != nil {
		t.Fatalf("claim live link: %v", err)
	}
}

// A moved sign-in ends the session that made the link; an ordinary link leaves it alone.
func TestLoginLink_MoveEndsMintingSession(t *testing.T) {
	h := newLinkHarness(t)
	live := func(c *http.Cookie) bool {
		_, ok := h.rt.libSessions.SessionIDFor(context.Background(), c.Value)
		return ok
	}
	old := sessionCookieForTest(t, h.rt, h.admin)
	_, plain := h.mint(`{}`, old)
	if rec := h.redeem(plain.URL, ""); rec.Code != http.StatusOK || !live(old) {
		t.Fatalf("ordinary link = %d, minting session live %v", rec.Code, live(old))
	}
	if rec, _ := h.mint(`{"move_session":true,"user":"`+h.user.Email+`"}`, old); rec.Code != http.StatusBadRequest {
		t.Fatalf("move to another account = %d", rec.Code)
	}
	_, move := h.mint(`{"move_session":true}`, old)
	if rec := h.redeem(move.URL, `,"preview":true`); rec.Code != http.StatusOK || !live(old) {
		t.Fatalf("preview = %d, minting session live %v", rec.Code, live(old))
	}
	rec := h.redeem(move.URL, "")
	if rec.Code != http.StatusOK || live(old) || !live(sessionCookieFromRecorder(t, rec)) {
		t.Fatalf("move = %d, minting session live %v", rec.Code, live(old))
	}
}

func TestLoginLink_MoveWaitsForSecondFactor(t *testing.T) {
	h := newMFAHarness(t)
	h.enrollTOTP()
	h.rt.tokenRedeemRateLimit = nil
	live := func() bool {
		_, ok := h.rt.libSessions.SessionIDFor(context.Background(), h.cookie.Value)
		return ok
	}
	lh := linkHarness{codeHarness: &codeHarness{t: t, rt: h.rt, db: h.db}, admin: h.userID}
	rec, link := lh.mint(`{"move_session":true}`, h.cookie)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
	token := h.mfaToken(lh.redeem(link.URL, ""))
	if !live() {
		t.Fatal("the minting session ended before the second factor")
	}
	if rec := h.verifyLogin(token, h.code(0)); rec.Code != http.StatusOK || live() {
		t.Fatalf("verify = %d, minting session live %v", rec.Code, live())
	}
}
