package core

import (
	"context"
	"sort"
)

// QueueEntry is one run waiting its turn for a node. Group is the fair share unit, normally the project.
type QueueEntry struct {
	ID    string
	Group string
}

// QueueOrderer is an optional capability of the active placement decider: it may reorder waiting runs.
type QueueOrderer interface {
	OrderQueue(ctx context.Context, entries []QueueEntry) ([]string, error)
}

// OrderQueue returns run ids in the order they should try for a node. The active decider may
// supply its own order; when it has none, or fails, groups take turns in arrival order.
func OrderQueue(ctx context.Context, entries []QueueEntry) []string {
	// ref: e69e725d487a
	if o, ok := Get().Placement.(QueueOrderer); ok {
		if ids, err := o.OrderQueue(ctx, entries); err == nil && sameIDs(ids, entries) {
			return ids
		}
	}
	return RoundRobin(entries)
}

// RoundRobin lets each group go once per round, oldest first within a group, so one busy
// project cannot hold the line. Groups are served in order of their oldest entry.
func RoundRobin(entries []QueueEntry) []string {
	var order []string
	lanes := map[string][]string{}
	for _, e := range entries {
		if _, seen := lanes[e.Group]; !seen {
			order = append(order, e.Group)
		}
		lanes[e.Group] = append(lanes[e.Group], e.ID)
	}
	out := make([]string, 0, len(entries))
	for len(out) < len(entries) {
		for _, g := range order {
			if q := lanes[g]; len(q) > 0 {
				out = append(out, q[0])
				lanes[g] = q[1:]
			}
		}
	}
	return out
}

// sameIDs guards against a decider that drops or invents runs.
func sameIDs(ids []string, entries []QueueEntry) bool {
	if len(ids) != len(entries) {
		return false
	}
	a := append([]string(nil), ids...)
	b := make([]string, len(entries))
	for i, e := range entries {
		b[i] = e.ID
	}
	sort.Strings(a)
	sort.Strings(b)
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
