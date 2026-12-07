package appsleep

import (
	"context"
	"sync/atomic"
	"time"
)

var stackSource atomic.Pointer[func(context.Context) bool]

// SetStackSource wires the live sleep.stack runtime setting. Nil turns stack sleep off.
func SetStackSource(fn func(context.Context) bool) {
	if fn == nil {
		stackSource.Store(nil)
		return
	}
	stackSource.Store(&fn)
}

// StackEnabled reports the current value so a change applies on the next tick.
func StackEnabled(ctx context.Context) bool {
	fn := stackSource.Load()
	return fn != nil && (*fn)(ctx)
}

var routeWaitSource atomic.Pointer[func(context.Context) time.Duration]

// SetRouteWaitSource wires the live appsleep.route_wait runtime setting. Nil reads the environment.
func SetRouteWaitSource(fn func(context.Context) time.Duration) {
	if fn == nil {
		routeWaitSource.Store(nil)
		return
	}
	routeWaitSource.Store(&fn)
}

func routeWait(ctx context.Context) time.Duration {
	if fn := routeWaitSource.Load(); fn != nil {
		return (*fn)(ctx)
	}
	return ConfigFromEnv(nil).RouteWait
}

// WakeTarget is the service a request for name must wake: name itself, or the
// sleeping member of its stack when stack sleep stopped name along with it.
func WakeTarget(ctx context.Context, sleep any, apps Apps, name string) string {
	if !StackEnabled(ctx) {
		return name
	}
	if a, ok := hasSleepRow(ctx, sleep, name); ok && a.Sleeping {
		return name
	}
	for _, m := range stackMembers(ctx, apps, name) {
		if a, ok := hasSleepRow(ctx, sleep, m); ok && a.Sleeping {
			return m
		}
	}
	return name
}
