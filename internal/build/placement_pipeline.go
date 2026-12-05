package build

import "context"

// pipelineEnvKind makes pipeline work a known environment so the managed tier is eligible.
const pipelineEnvKind = "pipeline"

// CurrentRunnerPolicy returns the live routing policy, false until one is wired.
func CurrentRunnerPolicy(ctx context.Context) (Policy, bool) {
	f := currentRunnerPolicy()
	if f == nil {
		return Policy{}, false
	}
	return f(ctx), true
}

// PlacePipelineJob places a CI job with the same order and control plane policy builds use.
// Personal builders never take pipeline work. Pool and label rules come from FilterPipelineNodes.
func PlacePipelineJob(nodes []NodeInfo, q Query, p Policy) Decision {
	if q.EnvKind == "" {
		q.EnvKind = pipelineEnvKind
	}
	q.AllowUntrustedPool = true
	eligible := filterNodes(nodes, func(n NodeInfo) bool { return n.Local || n.tier() != TrustPersonal })
	return ChooseBuildNode(eligible, q, p)
}
