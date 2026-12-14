package cdn

import (
	"sync"
	"time"
)

// Coalescer lets one purge per app through per window, so a burst of deploys
// stays under the provider's purge rate limit.
type Coalescer struct {
	mu   sync.Mutex
	last map[string]time.Time
}

// NewCoalescer returns an empty Coalescer.
func NewCoalescer() *Coalescer { return &Coalescer{last: map[string]time.Time{}} }

var defaultCoalescer = NewCoalescer()

// DefaultCoalescer is the process-wide coalescer the deploy hook uses.
func DefaultCoalescer() *Coalescer { return defaultCoalescer }

// Allow reports whether app may purge at now and, when it may, starts a new window.
// A window of zero or less never blocks.
func (c *Coalescer) Allow(app string, window time.Duration, now time.Time) bool {
	// ref: d7826921d7c3
	c.mu.Lock()
	defer c.mu.Unlock()
	if prev, ok := c.last[app]; ok && window > 0 && now.Sub(prev) < window {
		return false
	}
	c.last[app] = now
	return true
}

// Forget drops app's window so the next Allow passes, for tests and for an app that was deleted.
func (c *Coalescer) Forget(app string) {
	c.mu.Lock()
	delete(c.last, app)
	c.mu.Unlock()
}
