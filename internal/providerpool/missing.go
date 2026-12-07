package providerpool

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/provision"
)

// Provider warnings shown on a node whose machine is gone or going.
const (
	WarnMissing    = "missing"
	WarnDestroying = "destroying"
	WarnDestroyed  = "destroyed"
	WarnSuspended  = "suspended"
)

// fallbackMissingAfter applies when the setting is unreadable, so a bad read never makes a node look missing at once.
const fallbackMissingAfter = 3

// GoneState names a provider state that means the machine is leaving, or "" when it is not.
func GoneState(m Machine) string {
	// ref: ea77a00baec3
	switch m.RawState {
	case WarnDestroying, WarnDestroyed, WarnSuspended:
		return m.RawState
	}
	switch m.State {
	case string(provision.InstanceStateTerminating):
		return WarnDestroying
	case string(provision.InstanceStateTerminated):
		return WarnDestroyed
	}
	return ""
}

// Warning is the node warning code for a stored link state, or "" when nothing is wrong.
func Warning(lastState string, missing bool) string {
	switch lastState {
	case WarnDestroying, WarnDestroyed, WarnSuspended:
		return lastState
	}
	if missing {
		return WarnMissing
	}
	return ""
}

// Tracker flags linked machines that vanished from successful listings. It never
// removes a node, and a failed listing never reaches it.
type Tracker struct {
	After func(ctx context.Context) int
	// Mark sets (since non-nil) or clears (nil) the missing mark of one node's link.
	Mark func(ctx context.Context, nodeID string, since *time.Time, state string) error
	// Eligible says whether an account lists every machine it owns; nil means all do.
	Eligible func(ctx context.Context, accountID string) bool
	Logger   *slog.Logger

	mu     sync.Mutex
	misses map[string]int
}

// Observe applies one successful, complete listing of an account to its links.
func (t *Tracker) Observe(ctx context.Context, accountID string, machines []Machine, links []Link, at time.Time) {
	if t.Eligible != nil && !t.Eligible(ctx, accountID) {
		return
	}
	after := fallbackMissingAfter
	if t.After != nil {
		if n := t.After(ctx); n > 0 {
			after = n
		}
	}
	byID := make(map[string]Machine, len(machines))
	for _, m := range machines {
		byID[m.ID] = m
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.misses == nil {
		t.misses = map[string]int{}
	}
	for _, l := range links {
		if l.AccountID != accountID {
			continue
		}
		m, found := byID[l.MachineID]
		switch {
		case found && GoneState(m) != "":
			delete(t.misses, l.NodeID)
			t.mark(ctx, l.NodeID, &at, GoneState(m))
		case found:
			delete(t.misses, l.NodeID)
			if l.MissingSince != nil {
				t.mark(ctx, l.NodeID, nil, "")
			}
		default:
			t.misses[l.NodeID]++
			if t.misses[l.NodeID] >= after {
				t.mark(ctx, l.NodeID, &at, WarnMissing)
			}
		}
	}
}

func (t *Tracker) mark(ctx context.Context, nodeID string, since *time.Time, state string) {
	if t.Mark == nil {
		return
	}
	if err := t.Mark(ctx, nodeID, since, state); err != nil && t.Logger != nil {
		t.Logger.Warn("provider pool: mark node warning failed", slog.String("node", nodeID), slog.String("error", err.Error()))
	}
}
