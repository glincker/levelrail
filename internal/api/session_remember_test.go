package api

import (
	"context"
	"net/http"
	"testing"
	"time"
)

const rememberPath = "/api/v1/auth/session/remember"

func TestRememberSessionToggle(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	ageSessions(t, db, time.Hour)
	ctx := context.Background()
	info, ok := rt.libSessions.Lookup(ctx, admin.Value)
	if !ok {
		t.Fatal("no session")
	}

	rec := servePolicy(rt, authedRequest(t, admin, http.MethodPost, rememberPath, `{"remember":true}`))
	if rec.Code != http.StatusForbidden || policyCode(rec) != errCodeStepUpRequired {
		t.Fatalf("on without proof: %d %s", rec.Code, rec.Body)
	}
	if act, err := db.GetSessionActivity(ctx, info.SessionID); err != nil || act.Remembered {
		t.Fatalf("refused toggle still kept the session: %+v %v", act, err)
	}

	rec = servePolicy(rt, authedRequest(t, admin, http.MethodPost, rememberPath, `{"remember":true,"password":"`+testAdminPassword+`"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("on: %d %s", rec.Code, rec.Body)
	}
	cookie := sessionCookieFromRecorder(t, rec)
	if left := time.Until(cookie.Expires); left < 29*24*time.Hour || left > 30*24*time.Hour-30*time.Minute {
		t.Fatalf("cookie must end 30 days after sign-in, ends in %v", left)
	}

	rec = servePolicy(rt, authedRequest(t, admin, http.MethodPost, rememberPath, `{"remember":false}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("off: %d %s", rec.Code, rec.Body)
	}
	after, ok := rt.libSessions.Lookup(ctx, admin.Value)
	if !ok || time.Until(after.ExpiresAt) > 23*time.Hour {
		t.Fatalf("off did not restore the normal lifetime: %v %v", ok, after.ExpiresAt)
	}
	if act, err := db.GetSessionActivity(ctx, info.SessionID); err != nil || act.Remembered {
		t.Fatalf("still remembered: %+v %v", act, err)
	}
}

func TestRememberSessionRefusesTokenSessions(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	assertRoutesRequireAuth(t, rt, []routeCase{{http.MethodPost, rememberPath}})
	pinned, err := rt.sessions.createPinned("tok_1", []string{AbilityRoot}, "ci")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: pinned, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
	rec := servePolicy(rt, authedRequest(t, cookie, http.MethodPost, rememberPath, `{"remember":true,"password":"x"}`))
	if rec.Code == http.StatusOK {
		t.Fatal("a session minted from an API token was kept")
	}
}
