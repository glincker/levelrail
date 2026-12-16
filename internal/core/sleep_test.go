package core_test

import (
	"context"
	"errors"
	"testing"

	api "github.com/glincker/levelrail/coreapi"
	"github.com/glincker/levelrail/internal/core"
)

type fixedSleep struct {
	v   api.SleepVerdict
	err error
}

func (p fixedSleep) DecideSleep(context.Context, api.SleepFacts) (api.SleepVerdict, error) {
	return p.v, p.err
}

func TestJudgeSleepDecisionPath(t *testing.T) {
	t.Cleanup(core.Reset)
	idle := api.SleepFacts{IdleSecs: 600, WindowSecs: 600}
	core.Reset()
	if !core.JudgeSleep(context.Background(), idle).Sleep {
		t.Fatal("built-in must sleep an app idle for its whole window")
	}
	if core.JudgeSleep(context.Background(), api.SleepFacts{IdleSecs: 599, WindowSecs: 600}).Sleep {
		t.Fatal("built-in must keep an app awake inside its window")
	}
	core.Set(api.Deciders{Sleep: fixedSleep{err: errors.New("down")}})
	if core.JudgeSleep(context.Background(), idle).Sleep {
		t.Fatal("a decider error must keep the app awake")
	}
	core.Set(api.Deciders{Sleep: fixedSleep{v: api.SleepVerdict{Reason: "busy hour"}}})
	if v := core.JudgeSleep(context.Background(), idle); v.Sleep || v.Reason != "busy hour" {
		t.Fatalf("a stay verdict must pass through, got %+v", v)
	}
}
