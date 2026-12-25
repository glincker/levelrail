package appsleep

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync/atomic"
	"time"

	"github.com/glincker/levelrail/internal/store"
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
// sleeping member whose recorded stack sleep stopped name along with it.
func WakeTarget(ctx context.Context, sleep any, apps Apps, name string) string {
	if a, ok := hasSleepRow(ctx, sleep, name); ok && a.Sleeping {
		return name
	}
	for _, m := range stackMembers(ctx, apps, name) {
		if a, ok := hasSleepRow(ctx, sleep, m); ok && a.Sleeping && slices.Contains(recordedStack(ctx, sleep, apps, m, a), name) {
			return m
		}
	}
	return name
}

// HoldSettings is the sleep row whose hold settings and wake time govern a
// request for name: its own, or for a stack member with no row, that of the
// latest member whose stack sleep stopped it.
func HoldSettings(ctx context.Context, sleep any, apps Apps, name string) store.AppSleep {
	own, ok := hasSleepRow(ctx, sleep, name)
	if ok {
		return own
	}
	var lead store.AppSleep
	found := false
	for _, m := range stackMembers(ctx, apps, name) {
		if a, ok := hasSleepRow(ctx, sleep, m); ok && m != name && slices.Contains(recordedStack(ctx, sleep, apps, m, a), name) && (!found || a.Since.After(lead.Since)) {
			lead, found = a, true
		}
	}
	if !found {
		return own
	}
	return lead
}

// ErrStartHeld means a start would release saved changes that wait for approval, so nothing may wake the app.
var ErrStartHeld = errors.New(store.WakeHeldDetail)

var startHoldSource atomic.Pointer[func(context.Context, string) (string, error)]

// SetStartHoldSource wires the check for saved changes a start would release; it returns "" when name may start.
func SetStartHoldSource(fn func(ctx context.Context, name string) (string, error)) {
	if fn == nil {
		startHoldSource.Store(nil)
		return
	}
	startHoldSource.Store(&fn)
}

// startHeld returns ErrStartHeld with the reason, or the read error, when name must not be started.
func startHeld(ctx context.Context, name string) error {
	fn := startHoldSource.Load()
	if fn == nil {
		return nil
	}
	reason, err := (*fn)(ctx, name)
	if err != nil {
		return fmt.Errorf("check saved changes: %w", err)
	}
	if reason != "" {
		return StartHeldError(reason)
	}
	return nil
}

// StartHeldError is ErrStartHeld with the reason.
func StartHeldError(reason string) error { return fmt.Errorf("%w: %s", ErrStartHeld, reason) }

// stoppedStartHeld is startHeld for a wake: an app that is already up has nothing left to release.
func stoppedStartHeld(ctx context.Context, apps Apps, name string) error {
	svc, err := apps.GetDesiredService(ctx, name)
	if errors.Is(err, store.ErrServiceNotFound) || (err == nil && !svc.Suspended) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read %q: %w", name, err)
	}
	return startHeld(ctx, name)
}

// sleepHeld names the service whose saved changes would keep it from waking again, "" when all may sleep.
func sleepHeld(ctx context.Context, names []string) string {
	for _, n := range names {
		if err := startHeld(ctx, n); err != nil {
			return n + ": " + err.Error()
		}
	}
	return ""
}
