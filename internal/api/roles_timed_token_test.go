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

const grantStampLayout = "2006-01-02T15:04:05.000000000Z"

// tempRootUser returns a user on a viewer role holding a live temporary root grant.
func tempRootUser(t *testing.T, db *store.DB, email string) (userID string, grantEnds time.Time) {
	t.Helper()
	enableAccessRoles(t)
	u := storeUserForTest(t, db, email)
	ctx := context.Background()
	if err := db.SetUserRole(ctx, u.ID, "role_viewer"); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	g, err := db.GrantTimedRole(ctx, u.ID, "role_admin", "test", now.Add(time.Hour), now)
	if err != nil {
		t.Fatal(err)
	}
	return u.ID, g.ExpiresAt
}

func bearerPut(rt *Router, token, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPut, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, req)
	return rec
}

// Neither the grant's end nor the sweeper has run: the token alone must still lose root.
func TestAPITokenFromTempRootStopsAtExpiry(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, _ := tempRootUser(t, db, "tmproot@example.com")
	cookie := sessionCookieForTest(t, rt, uid)
	rec := postJSON(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"t","abilities":["root"],"expires_in_days":30}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body)
	}
	var res createTokenResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/users/" + uid + "/role"
	if rec := bearerPut(rt, res.Token, path, `{"role_id":"role_viewer"}`); rec.Code == http.StatusForbidden || rec.Code == http.StatusUnauthorized {
		t.Fatalf("token should hold root while the grant runs: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	if rec := bearerPut(rt, res.Token, path, `{"role_id":"role_viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("token after expiry = %d, want 403: %s", rec.Code, rec.Body)
	}
}

func TestAPITokenExpiryCappedAtGrant(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, ends := tempRootUser(t, db, "tmpcap@example.com")
	cookie := sessionCookieForTest(t, rt, uid)
	rec := postJSON(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"t","abilities":["root"],"expires_in_days":30}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body)
	}
	var res createTokenResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if res.ExpiresAt == nil || res.ExpiresAt.After(ends.Add(time.Second)) {
		t.Fatalf("expiry %v not capped at grant end %v", res.ExpiresAt, ends)
	}
	rec = postJSON(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"f","abilities":["read"],"no_expiry":true}`)
	if rec.Code == http.StatusCreated {
		t.Fatalf("no_expiry allowed during a temporary grant: %s", rec.Body)
	}
}

// CLI pairing and console tokens go through mintOwnedToken.
func TestOwnedTokenFromTempRootStopsAtExpiry(t *testing.T) {
	rt, db := newTestRouter(t)
	uid, ends := tempRootUser(t, db, "tmpcli@example.com")
	ctx := context.Background()
	raw, ids, err := rt.mintOwnedToken(ctx, uid, "cli", []string{AbilityRoot}, time.Now().Add(30*24*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	rec, err := rt.tokens.GetAPITokenByID(ctx, ids.legacyID)
	if err != nil || rec.ExpiresAt == nil || rec.ExpiresAt.After(ends.Add(time.Second)) {
		t.Fatalf("owned token expiry %v not capped at %v (%v)", rec, ends, err)
	}
	if _, err := db.ExecContext(ctx, `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format(grantStampLayout), uid); err != nil {
		t.Fatal(err)
	}
	if rec := bearerPut(rt, raw, "/api/v1/users/"+uid+"/role", `{"role_id":"role_viewer"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("owned token after expiry = %d, want 403: %s", rec.Code, rec.Body)
	}
}
