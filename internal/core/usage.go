package core

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

// Outcome says how one decision was answered.
type Outcome int

const (
	// OutcomeEngine means the external engine answered.
	OutcomeEngine Outcome = iota
	// OutcomeFellBack means the built-in decider answered instead.
	OutcomeFellBack
	// OutcomeRefused means the call failed closed or was paused with no answer.
	OutcomeRefused
)

// ServiceUsage is a point-in-time copy of one service's counters.
type ServiceUsage struct {
	ServedByEngine uint64
	FellBack       uint64
	Refused        uint64
	LastDecisionAt time.Time
}

type serviceCounter struct {
	engine, fellBack, refused atomic.Uint64
	lastUnixNano              atomic.Int64
}

// usage counts decisions per service in memory only; it restarts from zero with the process.
type usage struct {
	m sync.Map
}

func (u *usage) note(svc string, o Outcome) {
	// ref: f9b6a14a4913
	v, _ := u.m.LoadOrStore(svc, &serviceCounter{})
	c := v.(*serviceCounter) //nolint:forcetypeassert // only *serviceCounter is stored
	switch o {
	case OutcomeEngine:
		c.engine.Add(1)
	case OutcomeFellBack:
		c.fellBack.Add(1)
	case OutcomeRefused:
		c.refused.Add(1)
	}
	c.lastUnixNano.Store(time.Now().UnixNano())
}

// Snapshot copies the counters of every service that has seen a decision.
func (u *usage) snapshot() map[string]ServiceUsage {
	out := map[string]ServiceUsage{}
	u.m.Range(func(k, v any) bool {
		c := v.(*serviceCounter) //nolint:forcetypeassert // only *serviceCounter is stored
		su := ServiceUsage{ServedByEngine: c.engine.Load(), FellBack: c.fellBack.Load(), Refused: c.refused.Load()}
		if n := c.lastUnixNano.Load(); n > 0 {
			su.LastDecisionAt = time.Unix(0, n).UTC()
		}
		out[k.(string)] = su //nolint:forcetypeassert // keys are strings
		return true
	})
	return out
}

// Usage returns the per-service decision counters of this engine connection.
func (c *Client) Usage() map[string]ServiceUsage { return c.stats.snapshot() }

// OfferedServices lists the normalized service names the engine advertised in Hello.
func (c *Client) OfferedServices() []string {
	out := make([]string, 0, len(c.offered))
	for s := range c.offered {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
