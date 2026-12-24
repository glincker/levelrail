package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func mintSignInLink(rt *Router, bearer string, cookie *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/sign-in-links", nil)
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	if cookie != nil {
		req.AddCookie(cookie)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func signInLinkSecret(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var out signInLinkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode: %v: %s", err, rec.Body.String())
	}
	_, secret, ok := strings.Cut(out.URL, "/login#session_link=")
	if !ok || secret == "" {
		t.Fatalf("url = %q, want a fragment link", out.URL)
	}
	return secret
}

func ownedToken(t *testing.T, db *store.DB, owner, id, agent string, abilities []string) string {
	t.Helper()
	raw := "raw-" + id + "-0123456789abcdef"
	if err := db.SaveAPIToken(context.Background(), store.APIToken{
		ID: id, Name: id, TokenHash: hashToken(raw), Abilities: abilities,
		CreatedAt: time.Now(), AgentName: agent, OwnerUserID: owner,
	}); err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestSignInLink_SingleUseAndNeverWiderThanToken(t *testing.T) {
	h := newCodeHarness(t, false)
	rt, db := h.rt, h.db
	raw := ownedToken(t, db, h.user.ID, "tok_cli", "", []string{AbilityRead})
	rec := mintSignInLink(rt, raw, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
	secret := signInLinkSecret(t, rec)
	if _, err := db.GetSessionLinkTokenByHash(context.Background(), secret); err == nil {
		t.Fatal("the link secret is stored unhashed")
	}
	cross := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session-links/consume", strings.NewReader(`{"token":"`+secret+`"}`))
	cross.Header.Set("Content-Type", "application/json")
	cross.Header.Set("Origin", "https://evil.example")
	crossRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(crossRec, cross)
	if crossRec.Code != http.StatusForbidden {
		t.Fatalf("cross origin consume = %d", crossRec.Code)
	}
	first := postSessionLink(rt, "consume", secret, `,"confirm":true`)
	if first.Code != http.StatusOK {
		t.Fatalf("consume = %d: %s", first.Code, first.Body.String())
	}
	cookie := sessionCookieFromRecorder(t, first)
	write := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session-links", nil)
	write.AddCookie(cookie)
	writeRec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(writeRec, write)
	if writeRec.Code != http.StatusForbidden {
		t.Fatalf("read token session reached a root route: %d", writeRec.Code)
	}
	if again := postSessionLink(rt, "consume", secret, `,"confirm":true`); again.Code != http.StatusBadRequest {
		t.Fatalf("second consume = %d", again.Code)
	}
}

func TestSignInLink_Denied(t *testing.T) {
	h := newCodeHarness(t, false)
	agent := ownedToken(t, h.db, h.user.ID, "tok_agent", "bot", []string{AbilityRoot})
	orphan := ownedToken(t, h.db, "", "tok_system", "", []string{AbilityRoot})
	for name, tc := range map[string]struct {
		bearer string
		cookie *http.Cookie
		want   int
	}{
		"anonymous":       {want: http.StatusUnauthorized},
		"agent token":     {bearer: agent, want: http.StatusForbidden},
		"ownerless token": {bearer: orphan, want: http.StatusForbidden},
		"browser session": {cookie: h.userSession(), want: http.StatusForbidden},
	} {
		if rec := mintSignInLink(h.rt, tc.bearer, tc.cookie); rec.Code != tc.want {
			t.Errorf("%s: status = %d, want %d: %s", name, rec.Code, tc.want, rec.Body.String())
		}
	}
}

func TestSignInLink_RateLimited(t *testing.T) {
	t.Setenv("APP_AUTH_SIGN_IN_LINK_PER_HOUR", "1")
	h := newCodeHarness(t, false)
	raw := ownedToken(t, h.db, h.user.ID, "tok_rate", "", []string{AbilityRead})
	if rec := mintSignInLink(h.rt, raw, nil); rec.Code != http.StatusCreated {
		t.Fatalf("first = %d: %s", rec.Code, rec.Body.String())
	}
	if rec := mintSignInLink(h.rt, raw, nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second = %d", rec.Code)
	}
}

// The public options must not reveal whether anyone is signed in here.
func TestSignInOptions_SameWithAndWithoutALiveSession(t *testing.T) {
	h := newCodeHarness(t, false)
	h.rt.emailSender = nil
	if _, err := h.db.ExecContext(context.Background(), "DELETE FROM theauth_sessions"); err != nil {
		t.Fatal(err)
	}
	before := h.send(http.MethodGet, "/api/v1/auth/login-options", "", "").Body.String()
	h.userSession()
	if after := h.send(http.MethodGet, "/api/v1/auth/login-options", "", "").Body.String(); after != before {
		t.Fatalf("options leak session state: %s then %s", before, after)
	}
}

// A token minted through the real route, as the CLI login gets one, must work end to end.
func TestSignInLink_RouteMintedToken(t *testing.T) {
	h := newCodeHarness(t, false)
	created := h.send(http.MethodPost, "/api/v1/auth/tokens", `{"name":"cli","abilities":["read"]}`, "", h.userSession())
	var tok struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(created.Body.Bytes(), &tok); err != nil || tok.Token == "" {
		t.Fatalf("create token = %d: %s", created.Code, created.Body.String())
	}
	rec := mintSignInLink(h.rt, tok.Token, nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
	if got := postSessionLink(h.rt, "consume", signInLinkSecret(t, rec), `,"confirm":true`); got.Code != http.StatusOK {
		t.Fatalf("consume = %d: %s", got.Code, got.Body.String())
	}
}

// A link session is refused user-only reads with 401 while it is still signed in, so the
// dashboard must ask /auth/session before it treats a 401 as signed out.
func TestSignInLink_UserOnlyReadsDoNotEndTheSession(t *testing.T) {
	h := newCodeHarness(t, false)
	raw := ownedToken(t, h.db, h.user.ID, "tok_open", "", []string{AbilityRead})
	minted := mintSignInLink(h.rt, raw, nil)
	if minted.Code != http.StatusCreated {
		t.Fatalf("mint = %d: %s", minted.Code, minted.Body.String())
	}
	used := postSessionLink(h.rt, "consume", signInLinkSecret(t, minted), `,"confirm":true`)
	if used.Code != http.StatusOK {
		t.Fatalf("consume = %d: %s", used.Code, used.Body.String())
	}
	cookie := sessionCookieFromRecorder(t, used)
	for _, path := range []string{"/api/v1/auth/2fa", "/api/v1/auth/passkeys"} {
		if rec := sessionRequest(h.rt, http.MethodGet, path, "", cookie); rec.Code != http.StatusUnauthorized {
			t.Errorf("%s = %d, want 401 for a session with no user", path, rec.Code)
		}
	}
	for _, path := range []string{"/api/v1/auth/session", "/api/v1/shell"} {
		if rec := sessionRequest(h.rt, http.MethodGet, path, "", cookie); rec.Code != http.StatusOK {
			t.Errorf("%s = %d: %s", path, rec.Code, rec.Body.String())
		}
	}
	if err := h.db.RevokeAPIToken(context.Background(), "tok_open"); err != nil {
		t.Fatal(err)
	}
	if rec := sessionRequest(h.rt, http.MethodGet, "/api/v1/auth/session", "", cookie); rec.Code != http.StatusUnauthorized {
		t.Errorf("session after revoke = %d, want 401", rec.Code)
	}
}
