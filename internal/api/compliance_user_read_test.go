package api

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type userReadFails struct{ AuthStore }

func (userReadFails) GetUserByID(context.Context, string) (*store.User, error) {
	return nil, errors.New("read failed")
}

func TestComplianceRemoveUser_ReadErrorKeepsRoot(t *testing.T) {
	rt, db := newTestRouter(t)
	loginTestSession(t, rt, db)
	ctx := context.Background()
	users, err := db.ListUsers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	i := slices.IndexFunc(users, func(u store.User) bool { return slices.Contains(u.Abilities, AbilityRoot) })
	if i < 0 {
		t.Fatal("no root user")
	}
	member := storeUserForTest(t, db, "member@x.test")
	rt.auth = userReadFails{rt.auth}
	if err := rt.ComplianceUserRemover().RemoveUser(ctx, users[i].ID, member.ID); err == nil {
		t.Fatal("RemoveUser() error = nil, want the read failure")
	}
	if _, err := db.GetUserByID(ctx, users[i].ID); err != nil {
		t.Fatalf("root user after failed removal: %v", err)
	}
}
