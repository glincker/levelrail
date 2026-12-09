package core

import (
	"context"

	"github.com/glincker/levelrail/internal/placement"
)

// Simulate runs the what-if placement with the active decider choosing each node.
// A refusal reads exactly as the built-in scheduler words it.
func Simulate(ctx context.Context, cands []placement.Candidate, req placement.Request, count int) placement.Simulation {
	// ref: 9ab1c6b199f4
	return placement.SimulateWith(cands, req, count, deciderSpread(ctx))
}

// FailNodes simulates losing nodes with the active decider placing every displaced workload.
func FailNodes(ctx context.Context, cands []placement.Candidate, work []placement.Workload, dead func(placement.Candidate) bool) placement.Simulation {
	return placement.FailNodesWith(cands, work, dead, deciderSpread(ctx))
}

func deciderSpread(ctx context.Context) placement.SpreadFunc {
	return func(cands []placement.Candidate, req placement.Request) (placement.Decision, error) {
		return Spread(ctx, cands, req)
	}
}
