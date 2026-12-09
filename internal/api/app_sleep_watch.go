package api

import (
	"context"
	"strings"
	"sync"
	"time"
)

// A shared watch has no deadline of its own: it ends when its last waiter leaves.
const wakeWatchCeiling = 24 * time.Hour

// Stored wake times lose sub-second precision; a later start than this is a new wake.
const wakeWatchSlack = time.Second

// host is part of the key: each domain has its own route to probe.
type wakeWatchKey struct{ app, routed, host string }

// wakeWatches shares one readiness poll per waking app, so held requests from
// anonymous clients do not each query the store. The zero value is ready to use.
type wakeWatches struct {
	mu     sync.Mutex
	active map[wakeWatchKey]*wakeWatch
}

type wakeWatch struct {
	since   time.Time
	waiters int
	cancel  context.CancelFunc
	done    chan struct{}

	mu     sync.Mutex
	phases wakePhases
	ready  bool
}

func (w *wakeWatch) set(p wakePhases, ready bool) {
	// ref: 333e10ab66f1
	w.mu.Lock()
	defer w.mu.Unlock()
	w.phases, w.ready = p, ready
}

func (w *wakeWatch) result() (wakePhases, bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.phases, w.ready
}

func (g *wakeWatches) join(key wakeWatchKey, since time.Time, start func(context.Context, *wakeWatch)) (*wakeWatch, func()) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.active == nil {
		g.active = map[wakeWatchKey]*wakeWatch{}
	}
	w := g.active[key]
	if w == nil || since.After(w.since.Add(wakeWatchSlack)) {
		ctx, cancel := context.WithCancel(context.Background())
		w = &wakeWatch{since: since, cancel: cancel, done: make(chan struct{})}
		g.active[key] = w
		go start(ctx, w)
	}
	w.waiters++
	return w, func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		if w.waiters--; w.waiters > 0 {
			return
		}
		w.cancel()
		if g.active[key] == w {
			delete(g.active, key)
		}
	}
}

// awaitSharedReady is holdUntilReady for one of many waiters on the same wake.
func (rt *Router) awaitSharedReady(ctx context.Context, key wakeWatchKey, host string, since time.Time, timeout, poll time.Duration) (wakePhases, bool) {
	key.host = strings.ToLower(host)
	w, leave := rt.wakeWatches.join(key, since, func(wctx context.Context, w *wakeWatch) {
		defer close(w.done)
		phases, ready := rt.pollUntilReady(wctx, key.app, host, w.since, wakeWatchCeiling, poll,
			func(p wakePhases) { w.set(p, false) })
		w.set(phases, ready)
	})
	defer leave()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-w.done:
	case <-timer.C:
	case <-ctx.Done():
	}
	return w.result()
}
