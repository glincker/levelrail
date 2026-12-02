package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

// A permanent root-carrying role needs a fresh step-up, like the temporary one does.
func TestPermanentRootRoleNeedsStepUp(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	u := storeUserForTest(t, db, "newroot-perm@example.com")
	path := "/api/v1/users/" + u.ID + "/role"
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_admin"}`); rec.Code != http.StatusForbidden {
		t.Fatalf("root role without step-up = %d, want 403: %s", rec.Code, rec.Body)
	}
	if id, _ := db.UserRoleID(context.Background(), u.ID); id == "role_admin" {
		t.Fatal("role applied without step-up")
	}
	body := `{"role_id":"role_admin","step_up":{"method":"password","password":"` + testAdminPassword + `"}}`
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, body); rec.Code != http.StatusOK {
		t.Fatalf("root role with step-up = %d: %s", rec.Code, rec.Body)
	}
	if rec := roleReq(t, rt, cookie, http.MethodPut, path, `{"role_id":"role_viewer"}`); rec.Code != http.StatusOK {
		t.Fatalf("non-root role needs no step-up: %d %s", rec.Code, rec.Body)
	}
}

// A bearer caller is recorded as the token, not as a session with the token id.
func TestGrantRevokedAuditNamesBearerActor(t *testing.T) {
	enableAccessRoles(t)
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rec := postJSON(t, rt, cookie, http.MethodPost, "/api/v1/auth/tokens", `{"name":"ops","abilities":["root"],"expires_in_days":7}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body)
	}
	var res createTokenResponse
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	ctx := context.Background()
	u := storeUserForTest(t, db, "revoked-actor@example.com")
	_ = db.SetUserRole(ctx, u.ID, "role_viewer")
	now := time.Now()
	if _, err := db.GrantTimedRole(ctx, u.ID, "role_operator", "x", now.Add(time.Hour), now); err != nil {
		t.Fatal(err)
	}
	if rec := bearerPut(rt, res.Token, "/api/v1/users/"+u.ID+"/role", `{"role_id":"role_viewer"}`); rec.Code != http.StatusOK {
		t.Fatalf("assign: %d %s", rec.Code, rec.Body)
	}
	rows, _ := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{Action: auditActionRoleGrantRevoked})
	if len(rows) != 1 {
		t.Fatalf("revoked rows = %d", len(rows))
	}
	if rows[0].ActorType != store.PrincipalTypeToken || rows[0].ActorID != res.ID {
		t.Fatalf("actor = %s/%s, want token/%s", rows[0].ActorType, rows[0].ActorID, res.ID)
	}
}
