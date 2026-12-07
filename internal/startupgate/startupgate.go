// Package startupgate decides what a startup probe means for liveness: until
// it passes once, liveness stays off, and if it never passes within its
// failure budget the container is restarted.
package startupgate

import (
	"sync"
	"time"
)

// State is the gate's verdict for one container after an observation.
type State int

const (
	// Starting means the startup probe has not passed yet: skip liveness.
	Starting State = iota
	// Started means the probe passed: liveness takes over.
	Started
	// Failed means the probe used its whole failure budget: restart.
	Failed
)

type entry struct {
	started  bool
	failures int
	last     time.Time
}

// Gate tracks startup probe results per container, in memory only, like the
// liveness tracker: a control plane restart simply probes again.
type Gate struct {
	mu sync.Mutex
	m  map[string]*entry
}

// New returns an empty Gate.
func New() *Gate { return &Gate{m: make(map[string]*entry)} }

// Open reports whether liveness may run for container: its startup probe
// has passed.
func (g *Gate) Open(container string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.m[container]
	return e != nil && e.started
}

// Due reports whether the startup probe should run now, at most once per
// interval. A container that already started never needs it again.
func (g *Gate) Due(container string, now time.Time, interval time.Duration) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.m[container]
	if e == nil {
		return true
	}
	return !e.started && now.Sub(e.last) >= interval
}

// Observe records one startup probe result. maxFailures is the budget of
// consecutive failures; 0 or less never gives up.
func (g *Gate) Observe(container string, passed bool, maxFailures int, now time.Time) State {
	g.mu.Lock()
	defer g.mu.Unlock()
	e := g.m[container]
	if e == nil {
		e = &entry{}
		g.m[container] = e
	}
	e.last = now
	if passed {
		e.started, e.failures = true, 0
		return Started
	}
	if e.started {
		return Started
	}
	e.failures++
	if maxFailures > 0 && e.failures >= maxFailures {
		return Failed
	}
	return Starting
}

// Reset forgets container, so a restarted one must pass its startup probe again.
func (g *Gate) Reset(container string) {
	g.mu.Lock()
	delete(g.m, container)
	g.mu.Unlock()
}
