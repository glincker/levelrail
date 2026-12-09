package adapt

import "github.com/glincker/levelrail/internal/core/api"

// EnrollFacts builds the trust decider input; only plain facts cross, never tokens or keys.
func EnrollFacts(builder bool, nodeName string) api.EnrollFacts {
	// ref: b515c66e541c
	kind := "node"
	if builder {
		kind = "builder"
	}
	return api.EnrollFacts{Kind: kind, NodeName: nodeName}
}
