package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func postSessionLink(rt *Router, verb, secret, extra string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session-links/"+verb, strings.NewReader(`{"token":"`+secret+`"`+extra+`}`))
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func sessionRequest(rt *Router, method, path, body string, c *http.Cookie) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.AddCookie(c)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

// strangerLink is a link minted by another account, as sent to a victim.
func strangerLink(t *testing.T, h *codeHarness) string {
	t.Helper()
	other := h.user
	other.ID, other.Email, other.DisplayName = "user_stranger", "stranger@example.com", "Totally The Admin"
	if err := h.db.CreateUser(context.Background(), other); err != nil {
		t.Fatal(err)
	}
	rec := mintSignInLink(h.rt, ownedToken(t, h.db, other.ID, "tok_stranger", "", []string{AbilityRead}), nil)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
	return signInLinkSecret(t, rec)
}

func TestSessionLink_DeniedWithoutExplicitChoice(t *testing.T) {
	h := newCodeHarness(t, false)
	secret := strangerLink(t, h)
	mine := h.userSession()
	for name, tc := range map[string]struct {
		extra   string
		cookies []*http.Cookie
	}{
		"no confirm":             {},
		"confirm false":          {extra: `,"confirm":false`},
		"switch without confirm": {extra: `,"switch_account":true`, cookies: []*http.Cookie{mine}},
		"other session":          {extra: `,"confirm":true`, cookies: []*http.Cookie{mine}},
	} {
		rec := postSessionLink(h.rt, "consume", secret, tc.extra, tc.cookies...)
		if rec.Code != http.StatusConflict || len(rec.Result().Cookies()) != 0 {
			t.Errorf("%s: status = %d: %s", name, rec.Code, rec.Body.String())
		}
	}
	cross := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session-links/preview", strings.NewReader(`{"token":"`+secret+`"}`))
	cross.Header.Set("Content-Type", "application/json")
	cross.Header.Set("Origin", "https://evil.example")
	crossRec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(crossRec, cross)
	if crossRec.Code != http.StatusForbidden {
		t.Errorf("cross origin preview = %d", crossRec.Code)
	}

	var preview sessionLinkPreviewResponse
	got := postSessionLink(h.rt, "preview", secret, "", mine)
	if err := json.Unmarshal(got.Body.Bytes(), &preview); err != nil || got.Code != http.StatusOK {
		t.Fatalf("preview = %d: %s", got.Code, got.Body.String())
	}
	if preview.Email != "stranger@example.com" || !preview.ConfirmRequired || !preview.DifferentAccount || preview.CurrentEmail == "" {
		t.Fatalf("preview = %+v", preview)
	}

	switched := postSessionLink(h.rt, "consume", secret, `,"confirm":true,"switch_account":true`, mine)
	if switched.Code != http.StatusOK || !strings.Contains(switched.Body.String(), "stranger@example.com") || strings.Contains(switched.Body.String(), "Totally") {
		t.Fatalf("switch = %d: %s", switched.Code, switched.Body.String())
	}
	if old := sessionRequest(h.rt, http.MethodGet, "/api/v1/auth/session", "", mine); old.Code != http.StatusUnauthorized {
		t.Fatalf("old session survived a switch: %d", old.Code)
	}
	pinned := sessionCookieFromRecorder(t, switched)
	if made := sessionRequest(h.rt, http.MethodPost, "/api/v1/auth/tokens", `{"name":"x","abilities":["read"]}`, pinned); made.Code != http.StatusUnauthorized {
		t.Fatalf("link session created a token: %d %s", made.Code, made.Body.String())
	}
	if _, err := h.db.ExecContext(context.Background(), "UPDATE api_token_bindings SET instance_id = 'inst_other' WHERE token_id = 'tok_stranger'"); err != nil {
		t.Fatal(err)
	}
	if rec := sessionRequest(h.rt, http.MethodGet, "/api/v1/apps", "", pinned); rec.Code != http.StatusUnauthorized {
		t.Fatalf("session of a token bound elsewhere = %d", rec.Code)
	}
}

func TestSessionLink_RootLinkNeverReplacesAnotherAccountSilently(t *testing.T) {
	h := newCodeHarness(t, false)
	root := ownedToken(t, h.db, "", "tok_root", "", []string{AbilityRoot})
	mine := h.userSession()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/session-links", nil)
	req.Header.Set("Authorization", "Bearer "+root)
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, req)
	var minted mintSessionLinkResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &minted); err != nil || minted.Token == "" {
		t.Fatalf("mint = %d: %s", rec.Code, rec.Body.String())
	}
	if got := postSessionLink(h.rt, "consume", minted.Token, "", mine); got.Code != http.StatusConflict {
		t.Fatalf("silent replace = %d: %s", got.Code, got.Body.String())
	}
	if got := postSessionLink(h.rt, "consume", minted.Token, ""); got.Code != http.StatusOK {
		t.Fatalf("plain consume = %d: %s", got.Code, got.Body.String())
	}
}

func TestSessionLink_LibraryLinkPreviewDoesNotConsume(t *testing.T) {
	h := newCodeHarness(t, false)
	link, err := h.rt.libSessions.MintLink(context.Background(), toLibUser(h.user))
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		got := postSessionLink(h.rt, "preview", link, "")
		var preview sessionLinkPreviewResponse
		if err := json.Unmarshal(got.Body.Bytes(), &preview); err != nil || got.Code != http.StatusOK || preview.Email != h.user.Email || preview.ConfirmRequired {
			t.Fatalf("preview = %d: %s", got.Code, got.Body.String())
		}
	}
	stranger := postSessionLink(h.rt, "consume", strangerLink(t, h), `,"confirm":true`)
	cookie := sessionCookieFromRecorder(t, stranger)
	if got := postSessionLink(h.rt, "consume", link, "", cookie); got.Code != http.StatusConflict {
		t.Fatalf("library link replaced another session: %d: %s", got.Code, got.Body.String())
	}
	if got := postSessionLink(h.rt, "consume", link, `,"switch_account":true`, cookie); got.Code != http.StatusOK {
		t.Fatalf("switch = %d: %s", got.Code, got.Body.String())
	}
}
