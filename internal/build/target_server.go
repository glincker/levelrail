package build

import "context"

// targetServer builds on the app's own server when neither a build node nor the control plane
// (emulation included) can produce its platform. A pinned or control plane choice is kept.
func (r *Router) targetServer(ctx context.Context, nodes []NodeInfo, q Query, p Policy, d Decision) Decision {
	// ref: 016a875dc4a6
	if d.Node != "" || d.Kind == FallbackPinned || d.Kind == FallbackControlPlaneMode ||
		q.TargetNode == "" || q.TargetArch == "" || r.localCanBuild(ctx, q.TargetArch) {
		return d
	}
	for _, n := range nodes {
		if n.ID != q.TargetNode {
			continue
		}
		// The build node flag is a routing preference, every other gate still applies.
		n.AcceptsBuildWorkloads = true
		if !n.usable(p) || !archFits(n.Arch, q.TargetArch) || !n.offersDriver(q.Driver) ||
			!q.trustAllows(n, p) || !n.hasLabels(q.Labels) ||
			(!q.AllowUntrustedPool && n.Labels[PoolLabel] == PoolUntrusted) ||
			(p.PressureHold && n.Pressure == PressureCritical) {
			return d
		}
		return Decision{Node: n.ID, Trust: n.tier(), Reason: "the app's server " + n.label() +
			": no build node or emulation here builds for " + q.TargetArch}
	}
	return d
}
