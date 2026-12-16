package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/canary"
	"github.com/glincker/levelrail/internal/core"
)

type fixedJudge struct {
	v   api.CanaryVerdict
	err error
}

func (j fixedJudge) JudgeCanary(context.Context, api.CanaryFacts) (api.CanaryVerdict, error) {
	return j.v, j.err
}

func TestJudgeCanaryDecisionPath(t *testing.T) {
	t.Cleanup(core.Reset)
	pol := canary.Policy{Stages: []int{10, 50, 100}, Interval: time.Minute, MaxErrorRate: 0.02, MaxP95Ratio: 2}
	lim := canary.Limits{MinRequests: 20}
	healthy := canary.Input{Policy: pol, Limits: lim, Elapsed: 2 * time.Minute, Canary: canary.Sample{Requests: 100}, Baseline: canary.Sample{Requests: 100}}
	bad := healthy
	bad.Canary.Errors = 30

	core.Reset()
	if got, want := core.JudgeCanary(context.Background(), healthy), canary.Decide(healthy); got != want || got.Action != canary.Advance {
		t.Fatalf("built-in advance: got %+v want %+v", got, want)
	}
	if got, want := core.JudgeCanary(context.Background(), bad), canary.Decide(bad); got != want || got.Action != canary.Rollback {
		t.Fatalf("built-in rollback: got %+v want %+v", got, want)
	}

	core.Set(api.Deciders{Rollout: fixedJudge{err: errors.New("down")}})
	if got := core.JudgeCanary(context.Background(), healthy); got.Action != canary.Hold {
		t.Fatalf("a decider error must hold, got %+v", got)
	}
	core.Set(api.Deciders{Rollout: fixedJudge{v: api.CanaryVerdict{Action: "ship-it"}}})
	if got := core.JudgeCanary(context.Background(), healthy); got.Action != canary.Hold {
		t.Fatalf("an unknown verdict must hold, got %+v", got)
	}
	core.Set(api.Deciders{Rollout: fixedJudge{v: api.CanaryVerdict{Action: api.CanaryRollback, Reason: "engine says no"}}})
	if got := core.JudgeCanary(context.Background(), healthy); got.Action != canary.Rollback || got.Reason != "engine says no" {
		t.Fatalf("a rollback verdict must pass through, got %+v", got)
	}
}
