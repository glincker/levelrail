package docker

import (
	"context"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	helperRemoveTimeoutEnv     = "LEVELRAIL_HELPER_REMOVE_TIMEOUT_SECONDS"
	defaultHelperRemoveTimeout = 30 * time.Second
)

var helperRemoveSource atomic.Pointer[func() time.Duration]

// SetHelperRemoveTimeout installs a live source of the timeout, read on every removal.
func SetHelperRemoveTimeout(f func() time.Duration) { helperRemoveSource.Store(&f) }

func helperRemoveTimeout() time.Duration {
	// ref: e1a3b5541b3e
	if f := helperRemoveSource.Load(); f != nil {
		if d := (*f)(); d > 0 {
			return d
		}
	}
	if n, err := strconv.Atoi(strings.TrimSpace(os.Getenv(helperRemoveTimeoutEnv))); err == nil && n > 0 {
		return time.Duration(n) * time.Second
	}
	return defaultHelperRemoveTimeout
}

// ContainerRemover is the part of Runtime that helper cleanup needs.
type ContainerRemover interface {
	Remove(ctx context.Context, id string, force bool) error
}

// DetachedContext keeps cleanup running after ctx is cancelled, but bounded so
// a hung daemon cannot block the caller. The caller must call cancel.
func DetachedContext(ctx context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), helperRemoveTimeout())
}

// RemoveDetached force removes a helper container under DetachedContext.
func RemoveDetached(ctx context.Context, rt ContainerRemover, id string) error {
	rmCtx, cancel := DetachedContext(ctx)
	defer cancel()
	return rt.Remove(rmCtx, id, true)
}
