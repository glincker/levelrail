package appsleep

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"
)

// RouteGate orders sleep against the ingress, so a falling app's wake route is live before its container goes.
type RouteGate struct {
	mu             sync.Mutex
	begun, applied uint64
	falling        map[string]int
	waking         map[string]wakeMark
	wakes          uint64
	changed        chan struct{}
}

type wakeMark struct {
	seq       uint64
	at, until time.Time
}

// Routes is the gate shared by every sleep path and the ingress reconciler.
var Routes = &RouteGate{}

// BeginPass reports the apps falling asleep now; the ingress calls applied after its config is live.
func (g *RouteGate) BeginPass() (falling map[string]bool, applied func()) {
	// ref: 84ef84945a91
	g.mu.Lock()
	defer g.mu.Unlock()
	g.begun++
	seq := g.begun
	falling = make(map[string]bool, len(g.falling))
	for n := range g.falling {
		falling[n] = true
	}
	return falling, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		g.applied = max(g.applied, seq)
		if g.changed != nil {
			close(g.changed)
			g.changed = nil
		}
	}
}

// WakeWindow is how long after a wake the ingress keeps a backendless app on its wake route.
func (g *RouteGate) WakeWindow() time.Duration { return ConfigFromEnv(nil).HoldMax }

// Falling reports whether name is between its sleeping mark and its stop.
func (g *RouteGate) Falling(name string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.falling[name] > 0
}

func (g *RouteGate) fall(names []string) (release func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.falling == nil {
		g.falling = map[string]int{}
	}
	for _, n := range names {
		g.falling[n]++
	}
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, n := range names {
			if g.falling[n]--; g.falling[n] <= 0 {
				delete(g.falling, n)
			}
		}
	}
}

// MarkWaking keeps each app on its wake route until a backend is published or ttl passes.
func (g *RouteGate) MarkWaking(ttl time.Duration, names ...string) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.waking == nil {
		g.waking = map[string]wakeMark{}
	}
	g.wakes++
	now := time.Now()
	for _, n := range names {
		g.waking[n] = wakeMark{seq: g.wakes, at: now, until: now.Add(ttl)}
	}
}

// HoldUntil keeps name's wake mark at least until a request held on it gives up.
func (g *RouteGate) HoldUntil(name string, until time.Time) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m, ok := g.waking[name]; ok && until.After(m.until) {
		m.until = until
		g.waking[name] = m
	}
}

// Waking reports whether name was woken and has no fresh backend yet; seq names that wake, at when it began.
func (g *RouteGate) Waking(name string) (seq uint64, at time.Time, ok bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	m, ok := g.waking[name]
	if ok && time.Now().After(m.until) {
		delete(g.waking, name)
		return 0, time.Time{}, false
	}
	return m.seq, m.at, ok
}

// Woken drops the mark of wake seq once its backend is live; a newer wake keeps its own.
func (g *RouteGate) Woken(name string, seq uint64) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.waking[name].seq == seq {
		delete(g.waking, name)
	}
}

func markWaking(names ...string) { Routes.MarkWaking(ConfigFromEnv(nil).HoldMax, names...) }

// publish nudges and waits for a pass that began after this call to apply.
// With no ingress running there is no route to wait for.
func (g *RouteGate) publish(ctx context.Context, nudger Nudger, timeout time.Duration) error {
	g.mu.Lock()
	mark := g.begun
	g.mu.Unlock()
	if mark == 0 || nudger == nil || timeout <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	nudger.Nudge()
	for {
		g.mu.Lock()
		if g.applied > mark {
			g.mu.Unlock()
			return nil
		}
		if g.changed == nil {
			g.changed = make(chan struct{})
		}
		changed := g.changed
		g.mu.Unlock()
		select {
		case <-changed:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// publishWakeRoutes waits for the wake routes; a failure is logged and the sleep goes on.
func publishWakeRoutes(ctx context.Context, nudger Nudger, name string) {
	if err := Routes.publish(ctx, nudger, routeWait(ctx)); err != nil {
		slog.Warn("appsleep: wake route not confirmed, stopping anyway", slog.String("app", name), slog.String("error", err.Error()))
	}
}

// lockWakes holds every name's wake lock, in sorted order so two sleeps cannot deadlock.
func lockWakes(names []string) (unlock func()) {
	sorted := slices.Compact(slices.Sorted(slices.Values(names)))
	for _, n := range sorted {
		wakeLock(n).Lock()
	}
	return func() {
		for _, n := range sorted {
			wakeLock(n).Unlock()
		}
	}
}

// AwaitFallen returns once no sleep of name is in progress, so a request timed after it measures only the wake.
func AwaitFallen(name string) {
	if Routes.Falling(name) {
		mu := wakeLock(name)
		mu.Lock()
		defer mu.Unlock()
	}
}
