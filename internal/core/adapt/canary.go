package adapt

import (
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/canarypolicy"
)

// CanaryFactsFromInput flattens one observation into the decider contract; a manual pause becomes -1 seconds.
func CanaryFactsFromInput(in canary.Input) api.CanaryFacts {
	// ref: 469451b24da4
	pauses := make([]int64, len(in.Policy.Stages))
	for i := range pauses {
		pauses[i] = pauseSecs(in.Policy.PauseFor(i))
	}
	return api.CanaryFacts{
		Stage: in.Stage, StageWeights: append([]int(nil), in.Policy.Stages...), PauseSecs: pauses,
		ElapsedSecs: int64(in.Elapsed / time.Second),
		Canary:      sampleToAPI(in.Canary), Baseline: sampleToAPI(in.Baseline),
		HealthFailures: in.HealthFailures, AlertFiring: in.AlertFiring, AlertRuleID: in.Limits.AlertRuleID,
		MaxErrorRate: in.Policy.MaxErrorRate, MaxP95Ratio: in.Policy.MaxP95Ratio,
		MinRequests: in.Limits.MinRequests, P95FloorMS: in.Limits.P95FloorMS, MaxHealthFailures: in.Limits.MaxHealthFailures,
	}
}

// CanaryInputFromFacts rebuilds the stage machine input so the built-in judge runs the original logic.
func CanaryInputFromFacts(f api.CanaryFacts) canary.Input {
	pauses := make([]time.Duration, len(f.PauseSecs))
	for i, s := range f.PauseSecs {
		pauses[i] = time.Duration(s) * time.Second
		if s < 0 {
			pauses[i] = canarypolicy.ManualPause
		}
	}
	return canary.Input{
		Policy: canary.Policy{Stages: f.StageWeights, MaxErrorRate: f.MaxErrorRate, MaxP95Ratio: f.MaxP95Ratio, Pauses: pauses},
		Limits: canary.Limits{
			MinRequests: f.MinRequests, P95FloorMS: f.P95FloorMS, MaxHealthFailures: f.MaxHealthFailures, AlertRuleID: f.AlertRuleID,
		},
		Stage: f.Stage, Elapsed: time.Duration(f.ElapsedSecs) * time.Second,
		Canary: sampleFromAPI(f.Canary), Baseline: sampleFromAPI(f.Baseline),
		HealthFailures: f.HealthFailures, AlertFiring: f.AlertFiring,
	}
}

// CanaryVerdictToDecision maps a verdict to a decision; an unknown action holds so nothing is promoted by mistake.
func CanaryVerdictToDecision(v api.CanaryVerdict) canary.Decision {
	switch v.Action {
	case api.CanaryAdvance:
		return canary.Decision{Action: canary.Advance, Reason: v.Reason}
	case api.CanaryPromote:
		return canary.Decision{Action: canary.Promote, Reason: v.Reason}
	case api.CanaryRollback:
		return canary.Decision{Action: canary.Rollback, Reason: v.Reason}
	case api.CanaryHold:
		return canary.Decision{Action: canary.Hold, Reason: v.Reason}
	}
	return canary.Decision{Action: canary.Hold, Reason: "decision engine returned an unknown verdict; holding the stage"}
}

// CanaryDecisionToVerdict is the inverse used by the built-in judge.
func CanaryDecisionToVerdict(d canary.Decision) api.CanaryVerdict {
	return api.CanaryVerdict{Action: d.Action.String(), Reason: d.Reason}
}

func pauseSecs(d time.Duration) int64 {
	if d == canarypolicy.ManualPause {
		return -1
	}
	return int64(d / time.Second)
}

func sampleToAPI(s canary.Sample) api.CanarySample {
	return api.CanarySample{Requests: s.Requests, Errors: s.Errors, Latency: append([]uint64(nil), s.Latency[:]...)}
}

func sampleFromAPI(s api.CanarySample) canary.Sample {
	out := canary.Sample{Requests: s.Requests, Errors: s.Errors}
	copy(out.Latency[:], s.Latency)
	return out
}
