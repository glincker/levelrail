package core

import (
	"context"

	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/core/adapt"
)

// JudgeCanary asks the active rollout judge; an error or unknown verdict holds the stage, never promotes.
func JudgeCanary(ctx context.Context, in canary.Input) canary.Decision {
	// ref: a098698f635c
	v, err := Get().Rollout.JudgeCanary(ctx, adapt.CanaryFactsFromInput(in))
	if err != nil {
		return canary.Decision{Action: canary.Hold, Reason: "decision engine unavailable; holding the stage"}
	}
	return adapt.CanaryVerdictToDecision(v)
}
