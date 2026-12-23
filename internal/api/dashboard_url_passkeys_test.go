package api

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/descope/virtualwebauthn"

	"github.com/glincker/levelrail/internal/authengine"
)

func saveURL(t *testing.T, h *mfaHarness, body string, want int) string {
	t.Helper()
	rec := h.do(http.MethodPut, "/api/v1/settings/dashboard-url", body)
	if rec.Code != want {
		t.Fatalf("PUT %s = %d %s, want %d", body, rec.Code, rec.Body.String(), want)
	}
	return rec.Body.String()
}

// A saved dashboard URL must reach passkeys with no restart, and the old origin must stop working.
func TestDashboardURLAppliesToPasskeysLive(t *testing.T) {
	h := newMFAHarness(t)
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	eng, err := authengine.New(h.db.DB, authengine.Config{
		BaseURL: "http://localhost", EncryptionKey: key, TOTPIssuer: "test", TokenPrefix: "tk",
		Directory: authengine.NewDirectory(h.db.DB),
		MFA:       authengine.MFAConfig{LiveDashboardURL: authengine.DashboardURLSource(h.db.DB)},
		Sessions:  authengine.SessionsHooks{Mail: &authengine.MailRelay{}},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(eng.Close)
	h.rt = NewRouter(discardLogger(), testBrand(), h.db, WithAuthEngine(eng))
	h.cookie = loginTestSession(t, h.rt, h.db)

	options := func() (out loginOptionsResponse) {
		t.Helper()
		rec := h.do(http.MethodGet, "/api/v1/auth/login-options", "")
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}
	if o := options(); o.Passkeys || o.PasskeyOffReason != authengine.PasskeysOffNoURL {
		t.Fatalf("no url: %+v", o)
	}
	saveURL(t, h, `{"dashboard_url":"http://203.0.113.7:8080"}`, http.StatusOK)
	if o := options(); o.Passkeys || o.PasskeyOffReason != authengine.PasskeysOffIPAddress {
		t.Fatalf("ip url: %+v", o)
	}

	saveURL(t, h, `{"dashboard_url":"`+mfaTestOrigin+`"}`, http.StatusOK)
	k := h.registerPasskey("laptop")
	if target, body := h.passkeyAssertion(k, h.rp()); !hasSessionCookie(h.finishLogin(target, body)) {
		t.Fatal("passkey sign-in failed right after the url was saved")
	}
	saveURL(t, h, `{"dashboard_url":"http://example.com:8080"}`, http.StatusOK)

	const moved = `{"dashboard_url":"http://new.example.net"`
	var refused codedError
	if err := json.Unmarshal([]byte(saveURL(t, h, moved+`}`, http.StatusConflict)), &refused); err != nil || refused.Code != errCodePasskeysWouldStop {
		t.Fatalf("refusal = %+v, %v", refused, err)
	}
	if u, _ := h.db.GetDashboardURL(context.Background()); u != "http://example.com:8080" {
		t.Fatalf("refused save still stored %q", u)
	}
	saveURL(t, h, `{"dashboard_url":""}`, http.StatusConflict)
	if err := h.rt.setDashboardURLFromFix(context.Background(), "http://new.example.net", nil); err == nil {
		t.Fatal("a fix stranded passkeys without acceptance")
	}
	saveURL(t, h, moved+`,"accept_passkey_reset":true}`, http.StatusOK)

	if o := options(); o.PasskeyRPID != "new.example.net" {
		t.Fatalf("after move: %+v", o)
	}
	if target, body := h.passkeyAssertion(k, h.rp()); hasSessionCookie(h.finishLogin(target, body)) {
		t.Fatal("the old host still signs in after the url moved")
	}
	// Same RP ID, foreign origin.
	forged := virtualwebauthn.RelyingParty{Name: "x", ID: "new.example.net", Origin: mfaTestOrigin}
	if target, body := h.passkeyAssertion(k, forged); hasSessionCookie(h.finishLogin(target, body)) {
		t.Fatal("an origin outside the saved url was accepted")
	}

	t.Setenv(authengine.EnvWebAuthnRPID, "example.org")
	saveURL(t, h, `{"dashboard_url":"http://a.example.org"}`, http.StatusConflict)
	saveURL(t, h, `{"dashboard_url":"http://a.example.org","accept_passkey_reset":true}`, http.StatusOK)
	if o := options(); o.PasskeyRPID != "example.org" {
		t.Fatalf("env override lost: %+v", o)
	}
	saveURL(t, h, `{"dashboard_url":"http://b.example.org"}`, http.StatusOK)
}
