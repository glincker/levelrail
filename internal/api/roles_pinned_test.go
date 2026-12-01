package api

import (
	"context"
	"net/http"
	"testing"
	"time"
)

// A session link minted from a token follows its owner: ending the grant early removes root.
func TestPinnedSessionLosesRootWhenGrantEndsEarly(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "pinned@example.com")
	ctx := context.Background()
	_, ids, err := rt.mintOwnedToken(ctx, uid, "link", []string{AbilityRoot}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := rt.sessions.createPinned(ids.legacyID, []string{AbilityRoot}, "link")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: tok} //nolint:gosec // request cookie, not a response Set-Cookie
	path := "/api/v1/users/" + uid + "/role"
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_viewer"}`); rec.Code == http.StatusForbidden {
		t.Fatalf("pinned root should work while the grant runs: %s", rec.Body)
	}
	if err := db.SetUserRole(ctx, uid, "role_operator"); err != nil {
		t.Fatal(err)
	}
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("pinned session after the grant ended = %d, want 403: %s", rec.Code, rec.Body)
	}
}

// A pinned session survives a control plane restart and still ends with its token.
func TestPinnedSessionSurvivesRestartAndEndsWithToken(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "pinrestart@example.com")
	ctx := context.Background()
	_, ids, err := rt.mintOwnedToken(ctx, uid, "link", []string{AbilityRoot}, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	tok, err := rt.sessions.createPinned(ids.legacyID, []string{AbilityRoot}, "link")
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: sessionCookieName, Value: tok} //nolint:gosec // request cookie, not a response Set-Cookie
	restarted := NewRouter(rt.logger, testBrand(), db)
	path := "/api/v1/users/" + uid + "/role"
	if rec := roleReq(t, restarted, cookie, http.MethodPut, path, `{"role_id":"role_viewer"}`); rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
		t.Fatalf("pinned session after restart = %d: %s", rec.Code, rec.Body)
	}
	if err := db.RevokeAPIToken(ctx, ids.legacyID); err != nil {
		t.Fatal(err)
	}
	if rec := roleReq(t, NewRouter(rt.logger, testBrand(), db), cookie, http.MethodPut, path, `{"role_id":"role_viewer"}`); rec.Code != http.StatusUnauthorized {
		t.Fatalf("pinned session after token revoke = %d, want 401: %s", rec.Code, rec.Body)
	}
}
