package alerting

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"time"
)

// MeshLinkSource reports the server pairs whose private link is down.
// known is false when no server could report, and mesh off means no links.
type MeshLinkSource interface {
	DownMeshLinks(ctx context.Context) (down []string, known bool, err error)
}

// meshLinkTracker times each link on its own, so two short outages never add up to one alert.
type meshLinkTracker struct {
	mu    sync.Mutex
	since map[string]map[string]time.Time
}

// held records when each link went down and returns those down for at least hold.
func (t *meshLinkTracker) held(ruleID string, down []string, hold time.Duration, now time.Time) []string {
	// ref: 28cf93a6f648
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.since == nil {
		t.since = map[string]map[string]time.Time{}
	}
	seen := make(map[string]time.Time, len(down))
	var out []string
	for _, link := range down {
		first, ok := t.since[ruleID][link]
		if !ok {
			first = now
		}
		seen[link] = first
		if now.Sub(first) >= hold {
			out = append(out, link)
		}
	}
	t.since[ruleID] = seen
	return out
}

// evaluateMeshLink fires once a link stays down for hold and resolves when none is down.
// An unreadable mesh leaves the state as it was.
func evaluateMeshLink(ctx context.Context, src MeshLinkSource, t *meshLinkTracker, r Rule, hold time.Duration, now time.Time) (Rule, string, error) {
	next := r
	next.LastEvaluatedAt = &now
	down, known, err := src.DownMeshLinks(ctx)
	if err != nil {
		return r, "", fmt.Errorf("alerting: evaluate rule %q: mesh links: %w", r.ID, err)
	}
	if !known {
		return next, "", nil
	}
	if r.ForDuration > 0 {
		hold = r.ForDuration
	}
	held := t.held(r.ID, down, hold, now)
	v := float64(len(down))
	next.LastValue = &v
	// A firing rule stays firing while any link is down, so a restart does not flap it.
	firing := len(held) > 0 || (r.Firing && len(down) > 0)
	if len(held) == 0 {
		held = down
	}
	next = advanceState(next, r, firing, 0, now)
	if !next.Firing {
		return next, "", nil
	}
	return next, strings.Join(held, "; "), nil
}
