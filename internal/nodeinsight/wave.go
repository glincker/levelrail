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
	// Since is when the node first reported its current version.
	Since time.Time
}

// WaveDecision says whether a node may update now in a staged rollout.
type WaveDecision struct {
	// Wait is why the node must wait; empty when it may update.
	Wait string
	// Halted is true when a wave node failed on the target, so nobody else is tried.
	Halted bool
	// FailedNode names the wave node that failed.
	FailedNode string
	// Paused is true while an operator or an automatic halt holds the rollout.
	Paused bool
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

// WaveCheck is the single first-wave gate: size nodes go first, then the rest.
func WaveCheck(selfID string, size int, nodes []WaveNode, target string) WaveDecision {
	return WaveCheckWith(selfID, WaveOptions{Size: size}, nodes, target)
}

// WaveOptions tunes a staged rollout.
type WaveOptions struct {
	// Size is the nodes per wave; 0 turns staging off.
	Size int
	// Waves is how many waves the fleet is cut into; the last one takes the
	// remainder. Anything below 2 means two: the first wave, then everyone else.
	Waves int
	// Soak is how long a wave must run the target before the next one starts.
	Soak    time.Duration
	Now     time.Time
	Control RolloutControl
}

// EffectiveWaveSize is the larger of a fixed count and a percent of the fleet.
func EffectiveWaveSize(size, percent, total int) int {
	if percent > 0 && total > 0 {
		if p := (total*percent + 99) / 100; p > size {
			size = p
		}
	}
	return size
}

// WaveCheckWith holds a node until every earlier wave runs the target, is
// online and has soaked. It stops for good while a node rolled back from the
// target, and while the rollout is paused or aborted. Resuming skips the
// nodes that rolled back.
func WaveCheckWith(selfID string, o WaveOptions, nodes []WaveNode, target string) WaveDecision {
	if target == "" {
		return WaveDecision{}
	}
	c := o.Control.For(target)
	switch c.State {
	case RolloutPaused:
		return WaveDecision{Wait: "rollout paused: " + c.Reason, Halted: true, Paused: true, FailedNode: c.Node}
	case RolloutAborted:
		return WaveDecision{Wait: "rollout of " + target + " was aborted", Halted: true, Paused: true, FailedNode: c.Node}
	}
	if o.Size <= 0 {
		return WaveDecision{}
	}
	waves := max(o.Waves, 2)
	sorted := append([]WaveNode(nil), nodes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	waveOf := func(i int) int { return min(i/o.Size, waves-1) }
	mine := waves - 1
	for i, n := range sorted {
		if n.ID == selfID {
			mine = waveOf(i)
		}
	}
	if mine == 0 {
		return WaveDecision{}
	}
	resumed := c.State == RolloutResumed
	var earlier []WaveNode
	for i, n := range sorted {
		if waveOf(i) < mine {
			earlier = append(earlier, n)
		}
	}
	for _, n := range earlier {
		if n.RolledBackFrom == target && !resumed {
			return WaveDecision{Wait: "rollout halted: wave node " + n.ID + " rolled back from " + target, Halted: true, FailedNode: n.ID}
		}
	}
	for _, n := range earlier {
		if n.RolledBackFrom == target {
			continue
		}
		if !n.Online {
			return WaveDecision{Wait: "wave node " + n.ID + " is offline"}
		}
		if sk := Classify(n.Version, target); sk == SkewBehind || sk == SkewUnknown {
			return WaveDecision{Wait: "wave node " + n.ID + " has not updated to " + target + " yet"}
		}
		if o.Soak > 0 && !n.Since.IsZero() && o.Now.Sub(n.Since) < o.Soak {
			return WaveDecision{Wait: "wave node " + n.ID + " is still inside the " + o.Soak.String() + " health window on " + target}
		}
	}
	return WaveDecision{}
}

// Rollout is the staged rollout state shown in the update status.
type Rollout struct {
	WaveSize int `json:"wave_size"`
	// Waves is how many waves the fleet is cut into; 0 when staging is off.
	Waves int `json:"waves,omitempty"`
	// State is staged, paused, aborted or resumed; empty when staging is off.
	State string `json:"state,omitempty"`
	// CurrentWave is the first wave not yet fully on the target, counted from 1.
	CurrentWave int       `json:"current_wave,omitempty"`
	OnTarget    int       `json:"on_target,omitempty"`
	Total       int       `json:"total,omitempty"`
	Halted      bool      `json:"halted"`
	Target      string    `json:"target,omitempty"`
	FailedNode  string    `json:"failed_node,omitempty"`
	Reason      string    `json:"reason,omitempty"`
	At          time.Time `json:"at,omitempty"`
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
