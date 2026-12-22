package api

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/nodemaint"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/store"
)

func TestScheduledDrainRechecksCreator(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMultiNode(db, nodemove.Config{}, 21000, 21999))
	user := store.User{ID: "user_owner", Email: "owner@example.com", DisplayName: "Owner", Abilities: []string{AbilityRoot}, CreatedAt: time.Now()}
	for _, err := range []error{
		db.CreateUser(ctx, user),
		db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "late", Engine: store.EnginePostgres, Version: "16"}),
		db.UpdateDatabaseNode(ctx, "late", "node-b"),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	refusal := func(owner string) string {
		t.Helper()
		_, reason, err := rt.nodeDrainRefusal(ctx, owner, "node-b")
		if err != nil {
			t.Fatal(err)
		}
		return reason
	}
	if got := refusal(user.ID); got != "" {
		t.Fatalf("root creator refused: %s", got)
	}
	if got := refusal("user_missing"); got == "" {
		t.Fatal("an unknown creator must be refused")
	}

	// A database placed on the node after the window was made, which the creator is denied.
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_deny", Name: "deny-late", CreatedAt: time.Now(), UpdatedAt: time.Now(),
		Document: `{"Statement":[{"Effect":"Deny","Action":["write"],"Resource":["database:late"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_deny", "pol_deny", store.PrincipalTypeUser, user.ID); err != nil {
		t.Fatal(err)
	}
	if got := refusal(user.ID); !strings.Contains(got, "database late") {
		t.Fatalf("denied database not refused: %q", got)
	}

	if err := db.UpdateUserAbilities(ctx, user.ID, []string{AbilityRead}); err != nil {
		t.Fatal(err)
	}
	err := rt.StartNodeDrain(ctx, store.NodeMaintenance{ID: "w1", NodeID: "node-b", CreatedBy: user.ID})
	if !errors.Is(err, nodemaint.ErrDrainDenied) {
		t.Fatalf("demoted creator: err = %v", err)
	}
	entries, err := db.ListAuditEntries(ctx, 10, nil, store.AuditEntryFilter{})
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Method != AuditActionNodeMaintenanceSkipped || !strings.Contains(entries[0].Path, "root access") {
		t.Fatalf("audit = %+v", entries)
	}
}

func TestScheduledDrainClampsTokenToOwnerGrant(t *testing.T) {
	enableAccessRoles(t)
	ctx := context.Background()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMultiNode(db, nodemove.Config{}, 21000, 21999))
	u := storeUserForTest(t, db, "tmp@example.com")
	granted := time.Now().Add(-2 * time.Hour)
	for _, err := range []error{
		db.SetUserRole(ctx, u.ID, "role_viewer"),
		db.SaveAPIToken(ctx, store.APIToken{ID: "tok_tmp", Name: "tmp", TokenHash: "h", Abilities: []string{AbilityRoot}, OwnerUserID: u.ID, CreatedAt: granted}),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.GrantTimedRole(ctx, u.ID, "role_admin", "x", granted.Add(time.Hour), granted); err != nil {
		t.Fatal(err)
	}
	err := rt.StartNodeDrain(ctx, store.NodeMaintenance{ID: "w1", NodeID: "node-b", CreatedBy: "tok_tmp"})
	if !errors.Is(err, nodemaint.ErrDrainDenied) {
		t.Fatalf("expired grant did not block the drain: %v", err)
	}
}
