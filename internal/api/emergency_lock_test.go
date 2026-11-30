package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/store"
)

func lockBody(confirm, reason string) string {
	b, _ := json.Marshal(map[string]any{"confirm": confirm, "reason": reason, "step_up": map[string]string{"method": "password", "password": testAdminPassword}})
	return string(b)
}

func secondLogin(t *testing.T, rt *Router) *http.Cookie {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/login", strings.NewReader(`{"username":"`+testAdminUsername+`","password":"`+testAdminPassword+`"}`))
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	for _, c := range rec.Result().Cookies() {
		if c.Name == sessionCookieName {
			return c
		}
	}
	t.Fatalf("second login failed: %d %s", rec.Code, rec.Body)
	return nil
}

func serveReq(rt *Router, req *http.Request) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

func TestEmergencyLock_RevokesOthersKeepsCallerFreezesDeploys(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	other := secondLogin(t, rt)
	tok := mintTokenBody(t, rt, admin, `{"name":"ci","abilities":["read"]}`)
	ctx := context.Background()

	for name, body := range map[string]string{
		"no confirmation": lockBody("", "leak"),
		"wrong word":      lockBody("lock", "leak"),
		"no reason":       lockBody("LOCK", "  "),
	} {
		if rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-lock", body)); rec.Code != http.StatusBadRequest {
			t.Fatalf("%s accepted: %d", name, rec.Code)
		}
	}
	noProof := `{"confirm":"LOCK","reason":"leak"}`
	if rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-lock", noProof)); rec.Code != http.StatusForbidden {
		t.Fatalf("lock without step-up: %d", rec.Code)
	}
	if l, _ := db.EmergencyLockState(ctx); l.Locked {
		t.Fatal("a refused request locked the instance")
	}

	rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-lock", lockBody("LOCK", "suspected leak")))
	if rec.Code != http.StatusOK {
		t.Fatalf("lock: %d %s", rec.Code, rec.Body)
	}
	var res emergencyLockResult
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if !res.Locked || res.SessionsRevoked != 1 || res.TokensRevoked != 1 {
		t.Fatalf("result: %+v", res)
	}
	if rec := serveReq(rt, authedRequest(t, other, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusUnauthorized {
		t.Fatalf("other session still works: %d", rec.Code)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/apps", nil)
	req.Header.Set("Authorization", "Bearer "+tok.Token)
	if rec := serveReq(rt, req); rec.Code != http.StatusUnauthorized {
		t.Fatalf("token still works: %d", rec.Code)
	}
	if rec := serveReq(rt, authedRequest(t, admin, http.MethodGet, "/api/v1/security/emergency-lock", "")); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"locked":true`) {
		t.Fatalf("acting session lost or status wrong: %d %s", rec.Code, rec.Body)
	}
	st, err := deploy.CheckFreeze(ctx, db, "web", time.Now())
	if err != nil || !st.Frozen || !st.Locked {
		t.Fatalf("deploys not frozen: %+v %v", st, err)
	}
	rows, _ := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{Action: auditActionLock})
	if len(rows) != 1 || strings.Contains(rows[0].Detail, tok.Token) || !strings.Contains(rows[0].Detail, "suspected leak") {
		t.Fatalf("audit rows: %+v", rows)
	}

	// Unlock is separate, confirmed, needs the same step-up, and revives nothing.
	if rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-unlock", `{"confirm":"UNLOCK","reason":"cleared"}`)); rec.Code != http.StatusForbidden {
		t.Fatalf("unlock without step-up: %d", rec.Code)
	}
	if rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-unlock", `{"confirm":"LOCK","reason":"x"}`)); rec.Code != http.StatusBadRequest {
		t.Fatalf("unlock with wrong word: %d", rec.Code)
	}
	if rec := serveReq(rt, authedRequest(t, admin, http.MethodPost, "/api/v1/security/emergency-unlock", lockBody("UNLOCK", "cleared"))); rec.Code != http.StatusOK {
		t.Fatalf("unlock: %d %s", rec.Code, rec.Body)
	}
	if st, _ := deploy.CheckFreeze(ctx, db, "web", time.Now()); st.Frozen {
		t.Fatal("still frozen after unlock")
	}
	if rec := serveReq(rt, authedRequest(t, other, http.MethodGet, "/api/v1/auth/session", "")); rec.Code != http.StatusUnauthorized {
		t.Fatal("unlock revived a revoked session")
	}
}

func TestEmergencyLock_RootOnly(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	admin := loginTestSession(t, rt, db)
	tok := mintTokenBody(t, rt, admin, `{"name":"reader","abilities":["read","write"]}`)
	for _, path := range []string{"/api/v1/security/emergency-lock", "/api/v1/security/emergency-unlock"} {
		req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(`{"confirm":"LOCK","reason":"x"}`))
		req.Header.Set("Authorization", "Bearer "+tok.Token)
		if rec := serveReq(rt, req); rec.Code != http.StatusForbidden {
			t.Fatalf("%s non-root: %d", path, rec.Code)
		}
	}
	if rec := serveReq(rt, httptest.NewRequest(http.MethodPost, "/api/v1/security/emergency-lock", strings.NewReader(`{}`))); rec.Code != http.StatusUnauthorized {
		t.Fatalf("anonymous: %d", rec.Code)
	}
	if l, _ := db.EmergencyLockState(context.Background()); l.Locked {
		t.Fatal("denied caller locked the instance")
	}
}

func TestEmergencyLock_SurvivesReopenAndLockIsIdempotent(t *testing.T) {
	t.Parallel()
	_, db := newTestRouter(t)
	ctx := context.Background()
	now := time.Now()
	if err := db.SetEmergencyLock(ctx, "u1", "first", now); err != nil {
		t.Fatal(err)
	}
	if err := db.SetEmergencyLock(ctx, "u2", "second", now); err != nil {
		t.Fatal(err)
	}
	l, _ := db.EmergencyLockState(ctx)
	if !l.Locked || l.Reason != "first" || l.LockedBy != "u1" {
		t.Fatalf("second lock overwrote the first: %+v", l)
	}
	if was, _ := db.ClearEmergencyLock(ctx, "u1", now); !was {
		t.Fatal("clear reported no lock")
	}
	if was, _ := db.ClearEmergencyLock(ctx, "u1", now); was {
		t.Fatal("second clear reported a lock")
	}
}
