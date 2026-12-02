package nodeinsight

import (
	"encoding/json"
	"sort"
	"time"
)

// Rollout states an operator or an automatic halt can put a target in.
const (
	RolloutStaged  = "staged"
	RolloutPaused  = "paused"
	RolloutAborted = "aborted"
	RolloutResumed = "resumed"
)

// RolloutControl is the saved pause, abort or resume for one target version.
type RolloutControl struct {
	State  string    `json:"state"`
	Target string    `json:"target"`
	Node   string    `json:"node,omitempty"`
	Reason string    `json:"reason,omitempty"`
	By     string    `json:"by,omitempty"`
	At     time.Time `json:"at"`
}

// ParseRolloutControl reads the saved value; bad or empty input means no control.
func ParseRolloutControl(s string) RolloutControl {
	var c RolloutControl
	if s == "" || json.Unmarshal([]byte(s), &c) != nil {
		return RolloutControl{}
	}
	return c
}

// Encode is the string stored in the runtime setting.
func (c RolloutControl) Encode() string {
	b, err := json.Marshal(c)
	if err != nil {
		return ""
	}
	return string(b)
}

// For returns the control only while it names target, so a new release starts clean.
func (c RolloutControl) For(target string) RolloutControl {
	if c.Target != target {
		return RolloutControl{}
	}
	return c
}

// Transition returns the control after an operator action, or false when the
// action makes no sense now (resuming a rollout that is not stopped).
func (c RolloutControl) Transition(action, target, by string, now time.Time) (RolloutControl, bool) {
	cur := c.For(target)
	switch action {
	case "pause":
		if cur.State == RolloutPaused || cur.State == RolloutAborted {
			return cur, false
		}
		return RolloutControl{State: RolloutPaused, Target: target, Reason: "paused by " + by, By: by, At: now}, true
	case "abort":
		if cur.State == RolloutAborted {
			return cur, false
		}
		return RolloutControl{State: RolloutAborted, Target: target, Reason: "aborted by " + by, By: by, At: now}, true
	case "resume":
		if cur.State != RolloutPaused && cur.State != RolloutAborted {
			return cur, false
		}
		return RolloutControl{State: RolloutResumed, Target: target, By: by, At: now}, true
	}
	return cur, false
}

// BuildRollout summarizes staging for the status surface.
func BuildRollout(o WaveOptions, nodes []WaveNode, target string) Rollout {
	r := Rollout{WaveSize: o.Size, Total: len(nodes), Target: target}
	c := o.Control.For(target)
	if c.State == RolloutPaused || c.State == RolloutAborted {
		r.Halted, r.FailedNode, r.Reason, r.At = true, c.Node, c.Reason, c.At
	}
	if o.Size <= 0 && c.State == "" {
		return r
	}
	r.Waves = max(o.Waves, 2)
	r.State = RolloutStaged
	if c.State != "" {
		r.State = c.State
	}
	sorted := append([]WaveNode(nil), nodes...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].ID < sorted[j].ID })
	size := o.Size
	if size <= 0 {
		size = max(len(sorted), 1)
	}
	for i, n := range sorted {
		if sk := Classify(n.Version, target); sk != SkewBehind && sk != SkewUnknown {
			r.OnTarget++
		} else if r.CurrentWave == 0 {
			r.CurrentWave = min(i/size, r.Waves-1) + 1
		}
	}
	return r
}
