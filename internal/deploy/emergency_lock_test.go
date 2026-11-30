package deploy

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type lockedFreezeStore struct {
	lock store.EmergencyLock
	err  error
}

func (f lockedFreezeStore) ListDeployFreezeWindows(context.Context, ...string) ([]store.DeployFreezeWindow, error) {
	return nil, nil
}

func (f lockedFreezeStore) EmergencyLockState(context.Context) (store.EmergencyLock, error) {
	return f.lock, f.err
}

func TestCheckFreeze_EmergencyLock(t *testing.T) {
	ctx := context.Background()
	st, err := CheckFreeze(ctx, lockedFreezeStore{lock: store.EmergencyLock{Locked: true, Reason: "leak"}}, "web", time.Now())
	if err != nil || !st.Frozen || !st.Locked || st.Reason != "leak" {
		t.Fatalf("locked: %+v %v", st, err)
	}
	if got := (&FrozenError{Status: st}).Error(); got == "" || !errors.Is(&FrozenError{Status: st}, ErrFrozen) {
		t.Fatalf("error text %q", got)
	}
	if st, err := CheckFreeze(ctx, lockedFreezeStore{}, "web", time.Now()); err != nil || st.Frozen {
		t.Fatalf("unlocked: %+v %v", st, err)
	}
	// An unreadable lock must not read as unlocked.
	if _, err := CheckFreeze(ctx, lockedFreezeStore{err: errors.New("db down")}, "web", time.Now()); err == nil {
		t.Fatal("lock read error swallowed")
	}
}
