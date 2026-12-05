package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestTimedRoleGrant(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	u := storeUserForTest(t, db, "contractor@example.com")
	if err := db.SetUserRole(ctx, u.ID, "role_viewer"); err != nil {
		t.Fatal(err)
	}
	path := "/api/v1/users/" + u.ID + "/role"
	stepUp := `,"step_up":{"method":"password","password":"` + testAdminPassword + `"}`

	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_operator","expires_in":"4h"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("no step-up: %d %s", rec.Code, rec.Body)
	}
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_operator","expires_in":"99999h"`+stepUp+`}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), errCodeRoleGrantDuration) {
		t.Fatalf("too long: %d %s", rec.Code, rec.Body)
	}
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_operator","expires_in":"4h"`+stepUp+`}`); rec.Code != http.StatusOK {
		t.Fatalf("grant: %d %s", rec.Code, rec.Body)
	}
	got, _ := db.GetUserByEmail(ctx, "contractor@example.com")
	if !slices.Contains(got.Abilities, AbilityDeploy) {
		t.Fatalf("grant did not apply: %v", got.Abilities)
	}
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	expire := func() {
		t.Helper()
		if err := rt.expireRoleGrants(req, u.ID); err != nil {
			t.Fatal(err)
		}
	}
	expire()
	if got, _ = db.GetUserByEmail(ctx, "contractor@example.com"); !slices.Contains(got.Abilities, AbilityDeploy) {
		t.Fatal("grant ended before its time")
	}
	// Move the expiry into the past, the way four hours passing would.
	if _, err := db.ExecContext(ctx, `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000000000Z"), u.ID); err != nil {
		t.Fatal(err)
	}
	expire()
	got, _ = db.GetUserByEmail(ctx, "contractor@example.com")
	if slices.Contains(got.Abilities, AbilityDeploy) {
		t.Fatalf("abilities survived expiry: %v", got.Abilities)
	}
	if id, _ := db.UserRoleID(ctx, u.ID); id != "role_viewer" {
		t.Fatalf("role after expiry = %q", id)
	}
	for _, action := range []string{auditActionRoleGrantTimed, auditActionRoleGrantExpired} {
		rows, _ := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{Action: action})
		if len(rows) != 1 {
			t.Fatalf("audit rows for %s = %d, want 1", action, len(rows))
		}
	}
	expire()
	if rows, _ := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{Action: auditActionRoleGrantExpired}); len(rows) != 1 {
		t.Fatalf("expiry audited twice: %d", len(rows))
	}
}

func TestPermanentAssignEndsTimedGrant(t *testing.T) {
	enableAccessRoles(t)
	_, db := newTestRouter(t)
	ctx := context.Background()
	u := storeUserForTest(t, db, "p@example.com")
	_ = db.SetUserRole(ctx, u.ID, "role_viewer")
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, u.ID, "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	_ = db.SetUserRole(ctx, u.ID, "role_operator")
	done, err := db.RevertExpiredRoleGrants(ctx, u.ID, now.Add(2*time.Hour))
	if err != nil || len(done) != 0 {
		t.Fatalf("permanent assignment reverted later: %v %v", done, err)
	}
}

// A session that is already open loses the granted access the moment the grant expires.
func TestTimedGrantExpiresUnderOpenSession(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	admin, _ := db.GetUserByEmail(ctx, testAdminUsername)
	other := storeUserForTest(t, db, "o@example.com")
	now := time.Now()
	if err := db.SetUserRole(ctx, admin.ID, "role_admin"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GrantTimedRole(ctx, admin.ID, "role_viewer", "test", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if rec := roleReq(t, rt, cookie, http.MethodGet, "/api/v1/roles", ""); rec.Code != http.StatusOK {
		t.Logf("roles list while demoted: %d", rec.Code)
	}
	rec := roleReq(t, rt, cookie, http.MethodPut, "/api/v1/users/"+other.ID+"/role", `{"role_id":"role_viewer"}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("root route under a viewer grant = %d, want 403", rec.Code)
	}
	if _, err := db.ExecContext(ctx, `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, now.Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000000000Z"), admin.ID); err != nil {
		t.Fatal(err)
	}
	rec = roleReq(t, rt, cookie, http.MethodPut, "/api/v1/users/"+other.ID+"/role", `{"role_id":"role_viewer"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("after expiry the same session must have root again: %d %s", rec.Code, rec.Body)
	}
}

// A token minted while a grant ran stops carrying the granted abilities once the grant ends.
func TestTokenClampedAfterGrantExpiry(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	ctx := context.Background()
	u := storeUserForTest(t, db, "tok@example.com")
	_ = db.SetUserRole(ctx, u.ID, "role_viewer")
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, u.ID, "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	granted := []string{AbilityRead, AbilityDeploy}
	if got := rt.clampToOwnerAbilities(ctx, u.ID, granted); !slices.Contains(got, AbilityDeploy) {
		t.Fatalf("clamped while the grant is live: %v", got)
	}
	if _, err := db.RevertExpiredRoleGrants(ctx, "", now.Add(2*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if got := rt.clampToOwnerAbilities(ctx, u.ID, granted); slices.Contains(got, AbilityDeploy) {
		t.Fatalf("token kept deploy after expiry: %v", got)
	}
}

// A failing expiry check refuses the request instead of serving stale access.
func TestGrantExpiryFailureRefuses(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if _, err := db.ExecContext(context.Background(), `DROP TABLE role_grants`); err != nil {
		t.Fatal(err)
	}
	rec := servePolicy(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps", ""))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503: %s", rec.Code, rec.Body)
	}
}

// A sweep with no request ends due grants for every user.
func TestSweepEndsGrantsForAllUsers(t *testing.T) {
	enableAccessRoles(t)
	_, db := newTestRouter(t)
	ctx := context.Background()
	u := storeUserForTest(t, db, "sw@example.com")
	_ = db.SetUserRole(ctx, u.ID, "role_viewer")
	now := time.Now()
	_, _ = db.GrantTimedRole(ctx, u.ID, "role_operator", "x", now.Add(time.Minute), now)
	done, err := db.RevertExpiredRoleGrants(ctx, "", now.Add(time.Hour))
	if err != nil || len(done) != 1 {
		t.Fatalf("sweep = %v %v", done, err)
	}
	if id, _ := db.UserRoleID(ctx, u.ID); id != "role_viewer" {
		t.Fatalf("role = %q", id)
	}
}

func TestUserListShowsGrantEndAndExpiresDueGrants(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	uid, _ := tempRootUser(t, db, "listed@example.com")
	if rec := roleReq(t, rt, cookie, http.MethodGet, "/api/v1/users", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"role_expires_at"`) {
		t.Fatalf("list during grant: %d %s", rec.Code, rec.Body)
	}
	if _, err := db.ExecContext(context.Background(), `UPDATE role_grants SET expires_at = ? WHERE user_id = ?`, time.Now().Add(-time.Minute).UTC().Format("2006-01-02T15:04:05.000000000Z"), uid); err != nil {
		t.Fatal(err)
	}
	if rec := roleReq(t, rt, cookie, http.MethodGet, "/api/v1/users", ""); strings.Contains(rec.Body.String(), `"role_expires_at"`) {
		t.Fatalf("list after expiry: %s", rec.Body)
	}
}
