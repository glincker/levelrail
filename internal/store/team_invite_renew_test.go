package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestRenewTeamInviteUnknown(t *testing.T) {
	err := openTestDB(t).RenewTeamInvite(context.Background(), TeamInvite{ID: "tinv_missing", TeamID: "t1", CreatedAt: time.Now(), ExpiresAt: time.Now()})
	if !errors.Is(err, ErrTeamInviteInvalid) {
		t.Fatalf("err = %v, want ErrTeamInviteInvalid", err)
	}
}
