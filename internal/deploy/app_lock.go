package deploy

import (
	"context"

	"github.com/glincker/levelrail/internal/store"
)

// AppLockReader reads the protection an operator put on one app; *store.DB satisfies it.
type AppLockReader interface {
	GetAppProtection(ctx context.Context, app string) (*store.AppProtection, error)
}

// AppLockUnreadable is the reason given when the lock state is unknown. Callers treat it as locked.
const AppLockUnreadable = "could not check whether the app is protected"

// LockReason says why app may not be changed, or "". An unreadable lock is a reason too.
func LockReason(ctx context.Context, r AppLockReader, app string) string {
	// ref: 8e91b92ef886
	p, err := r.GetAppProtection(ctx, app)
	if err != nil {
		return AppLockUnreadable
	}
	if p == nil {
		return ""
	}
	if p.Held {
		return p.Reason
	}
	return "app is protected: " + p.Reason
}

// AppLockReason is LockReason for the unattended paths, which only hold a FreezeStore.
// A store that keeps no protection has nothing locked.
func AppLockReason(ctx context.Context, fs FreezeStore, app string) string {
	r, ok := fs.(AppLockReader)
	if !ok {
		return ""
	}
	return LockReason(ctx, r, app)
}
