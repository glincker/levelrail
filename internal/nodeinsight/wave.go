package nodeinsight

import (
	"sort"
	"sync"
	"time"
)

// WaveNode is one node's update state for staged rollouts.
type WaveNode struct {
	ID     string
	Online bool
	// Version is the agent version the node reports.
	Version string
	// RolledBackFrom is the version the node was returned from after failing health.
	RolledBackFrom string
}

// WaveDecision says whether a node may update now in a staged rollout.
type WaveDecision struct {
	// Wait is why the node must wait; empty when it may update.
	Wait string
	// Halted is true when a wave node failed on the target, so nobody else is tried.
	Halted bool
	// FailedNode names the wave node that failed.
	FailedNode string
}

// WaveIDs returns the first size node ids in id order: the nodes that update
// before the rest of the fleet.
func WaveIDs(ids []string, size int) []string {
	if size <= 0 {
		return nil
	}
	sorted := append([]string(nil), ids...)
	sort.Strings(sorted)
	if size > len(sorted) {
		size = len(sorted)
	}
	return sorted[:size]
}

// WaveCheck holds every node outside the first wave until the wave runs the
// target and is online, and halts for good while a wave node rolled back from
// it. Size 0 turns staging off.
func WaveCheck(selfID string, size int, nodes []WaveNode, target string) WaveDecision {
	if size <= 0 || target == "" {
		return WaveDecision{}
	}
	ids := make([]string, 0, len(nodes))
	byID := make(map[string]WaveNode, len(nodes))
	for _, n := range nodes {
		ids = append(ids, n.ID)
		byID[n.ID] = n
	}
	wave := WaveIDs(ids, size)
	for _, id := range wave {
		if id == selfID {
			return WaveDecision{}
		}
	}
	for _, id := range wave {
		n := byID[id]
		if n.RolledBackFrom == target {
			return WaveDecision{Wait: "rollout halted: wave node " + id + " rolled back from " + target, Halted: true, FailedNode: id}
		}
	}
	for _, id := range wave {
		n := byID[id]
		if !n.Online {
			return WaveDecision{Wait: "wave node " + id + " is offline"}
		}
		if sk := Classify(n.Version, target); sk == SkewBehind || sk == SkewUnknown {
			return WaveDecision{Wait: "wave node " + id + " has not updated to " + target + " yet"}
		}
	}
	return WaveDecision{}
}

// Rollout is the staged rollout state shown in the update status.
type Rollout struct {
	WaveSize   int       `json:"wave_size"`
	Halted     bool      `json:"halted"`
	Target     string    `json:"target,omitempty"`
	FailedNode string    `json:"failed_node,omitempty"`
	Reason     string    `json:"reason,omitempty"`
	At         time.Time `json:"at,omitempty"`
}

// RolloutHalt remembers the latest halt per control plane process.
type RolloutHalt struct {
	mu sync.Mutex
	r  Rollout
}

// Record stores a halt for target; the first reason for a target is kept.
func (h *RolloutHalt) Record(target, node, reason string, now time.Time) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.r.Halted && h.r.Target == target {
		return
	}
	h.r = Rollout{Halted: true, Target: target, FailedNode: node, Reason: reason, At: now}
}

// Current returns the halt for target, or an empty Rollout when the target moved on.
func (h *RolloutHalt) Current(target string) Rollout {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.r.Target != target {
		return Rollout{}
	}
	return h.r
}

// Peek returns the stored halt whatever the target.
func (h *RolloutHalt) Peek() Rollout {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.r
}

// Snapshot returns a node's version state without recording an observation.
func (t *VersionTracker) Snapshot(id string) VersionHealth {
	t.mu.Lock()
	defer t.mu.Unlock()
	if h := t.nodes[id]; h != nil {
		return *h
	}
	return VersionHealth{}
}
