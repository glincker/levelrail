package build

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"time"
)

// DefaultMaxWait bounds how long a build or image pull may wait on host pressure.
const DefaultMaxWait = 30 * time.Minute

const waitingForSlot = "waiting: for a free build slot"

// ErrWaitTimeout is the cause of a build or image pull that waited too long to start.
var ErrWaitTimeout = errors.New("gave up waiting to start")

var maxWaitResolver atomic.Pointer[func(context.Context) time.Duration]

// SetMaxWaitResolver wires the live setting; nil restores the default. Zero waits without limit.
func SetMaxWaitResolver(fn func(context.Context) time.Duration) {
	// ref: 12609ee99b0e
	if fn == nil {
		maxWaitResolver.Store(nil)
		return
	}
	maxWaitResolver.Store(&fn)
}

func maxWait(ctx context.Context) time.Duration {
	if fn := maxWaitResolver.Load(); fn != nil {
		return (*fn)(ctx)
	}
	return DefaultMaxWait
}

// boundWait derives a context that ends with ErrWaitTimeout once the wait limit passes.
func boundWait(ctx context.Context) (context.Context, context.CancelFunc) {
	limit := maxWait(ctx)
	if limit <= 0 {
		return context.WithCancel(ctx)
	}
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("%w after %s", ErrWaitTimeout, limit))
}

// boundSlotWait allows a slot wait the limit plus two build timeouts, so one long build ahead never fails the next.
func boundSlotWait(ctx context.Context, buildTimeout time.Duration) (context.Context, context.CancelFunc) {
	limit := maxWait(ctx)
	if limit <= 0 {
		return context.WithCancel(ctx)
	}
	if buildTimeout <= 0 {
		buildTimeout = DefaultBuildTimeout
	}
	limit += 2 * buildTimeout
	return context.WithTimeoutCause(ctx, limit, fmt.Errorf("%w after %s (a slot wait may last build.max_wait_seconds plus twice the build timeout)", ErrWaitTimeout, limit))
}

// waitFailure explains a failed wait and, when the limit ended it, what to do next.
func waitFailure(wctx context.Context, what string, err error) error {
	if cause := context.Cause(wctx); errors.Is(cause, ErrWaitTimeout) {
		return fmt.Errorf("build: %w for %s: check host pressure and the build queue, free resources or build on another server, then deploy again (limit: setting build.max_wait_seconds)", cause, what)
	}
	return fmt.Errorf("build: waiting for %s: %w", what, err)
}
