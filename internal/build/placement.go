package build

import (
	"errors"
	"fmt"
	"strings"
)

// Control plane policies for builds.
const (
	// ControlPlaneLastResort builds on the control plane only when no build node can take the job.
	ControlPlaneLastResort = "last_resort"
	// ControlPlaneNever never builds on the control plane.
	ControlPlaneNever = "never"
	// ControlPlaneAllow ranks the control plane as a normal candidate at its place in the order.
	ControlPlaneAllow = "allow"
)

// PlacementControlPlane is the order entry that stands for the control plane itself.
const PlacementControlPlane = "control_plane"

// ErrControlPlaneBuildBlocked is returned when the policy forbids the control plane and no build node can take the build.
var ErrControlPlaneBuildBlocked = errors.New("build: the control plane may not build and no build node can take this build")

const placementNeverFormat = "build placement: the control plane is set to never build and no build node can take this build (%s). Bring a build node online or set build.control_plane_policy to last_resort"

// ParseControlPlanePolicy maps a stored value to a policy, defaulting to last_resort.
func ParseControlPlanePolicy(v string) string {
	switch v {
	case ControlPlaneNever, ControlPlaneAllow:
		return v
	}
	return ControlPlaneLastResort
}

// localNode returns the control plane's own node when the list carries it.
func localNode(nodes []NodeInfo) *NodeInfo {
	for i := range nodes {
		if nodes[i].Local {
			return &nodes[i]
		}
	}
	return nil
}

// blockControlPlane turns any control plane fallback into a refusal when the policy is never.
func blockControlPlane(d Decision, p Policy) Decision {
	if p.ControlPlane != ControlPlaneNever || d.Node != "" || d.Kind == FallbackNone || d.Kind == FallbackUnconfigured {
		return d
	}
	why := strings.TrimPrefix(d.Reason, "control plane: ")
	return Decision{Reason: fmt.Sprintf(placementNeverFormat, why), Kind: FallbackControlPlaneBlocked, Arch: d.Arch}
}

// placeByOrder picks the default node, then the first node in the order that is eligible and has a free slot.
// ok is false when the operator set nothing or nothing listed fits, leaving the choice to the strategy.
func placeByOrder(live []NodeInfo, q Query, p Policy, cp *NodeInfo) (Decision, bool) {
	if p.DefaultNode == "" && len(p.PlacementOrder) == 0 {
		return Decision{}, false
	}
	for _, n := range live {
		if q.Preferred != "" && (n.ID == q.Preferred || n.Name == q.Preferred) {
			return Decision{}, false
		}
	}
	type step struct {
		id     string
		reason string
	}
	steps := make([]step, 0, len(p.PlacementOrder)+1)
	if p.DefaultNode != "" {
		steps = append(steps, step{p.DefaultNode, "build placement: default build node "})
	}
	for i, id := range p.PlacementOrder {
		steps = append(steps, step{id, fmt.Sprintf("build placement: place %d in the build order, ", i+1)})
	}
	for _, s := range steps {
		if s.id == PlacementControlPlane {
			if p.ControlPlane == ControlPlaneAllow && controlPlaneFits(cp, q, p) {
				return Decision{Reason: "control plane: ranked first among eligible nodes by the build placement order", Kind: FallbackPlacementOrder}, true
			}
			continue
		}
		for _, n := range live {
			if n.ID == s.id && n.freeSlots() > 0 && placementFits(n, q, p) {
				return Decision{Node: n.ID, Trust: n.tier(), Reason: s.reason + n.label()}, true
			}
		}
	}
	return Decision{}, false
}

func placementFits(n NodeInfo, q Query, p Policy) bool {
	if q.TargetArch != "" && n.Arch != "" && !archFits(n.Arch, q.TargetArch) {
		return false
	}
	return !p.PressureHold || n.Pressure != PressureCritical
}

func controlPlaneFits(cp *NodeInfo, q Query, p Policy) bool {
	if q.TargetArch != "" && p.ControlPlaneArch != "" && p.ControlPlaneArch != q.TargetArch {
		return false
	}
	if cp == nil {
		return len(q.Labels) == 0
	}
	if cp.Draining || !cp.hasLabels(q.Labels) {
		return false
	}
	return cp.freeSlots() > 0
}
