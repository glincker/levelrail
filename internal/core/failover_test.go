package core_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/core/api"
	"github.com/glincker/levelrail/internal/core/builtin"
	"github.com/glincker/levelrail/internal/nodefailure"
	"github.com/glincker/levelrail/internal/store"
)

type failingFailover struct{ api.Failover }

func (failingFailover) JudgeNode(context.Context, api.NodeFacts) (api.NodeVerdict, error) {
	return api.NodeVerdict{}, errors.New("down")
}

func (failingFailover) PlanEvacuation(context.Context, api.EvacRequest) (api.EvacPlan, error) {
	return api.EvacPlan{}, errors.New("down")
}

type oddFailover struct{ api.Failover }

func (oddFailover) JudgeNode(context.Context, api.NodeFacts) (api.NodeVerdict, error) {
	return api.NodeVerdict{Phase: "exploded"}, nil
}

func TestJudgeAndPlanMatchNodeFailure(t *testing.T) {
	t.Cleanup(core.Reset)
	ctx := context.Background()
	for _, f := range []nodefailure.Facts{
		{NodeID: "n", Seen: true, SilentNanos: int64(time.Minute), GraceNanos: int64(5 * time.Minute), Mode: store.NodeFailureModeAuto},
		{NodeID: "n", Seen: true, SilentNanos: int64(time.Minute), GraceNanos: int64(5 * time.Minute), HasState: true, Phase: store.NodeFailurePhaseUnreachable, AllFenced: true},
		{NodeID: "n", Seen: false, Mode: store.NodeFailureModeAuto, GraceNanos: int64(5 * time.Minute)},
		{NodeID: "n", Seen: false, Mode: store.NodeFailureModeOff},
		{NodeID: "n", Seen: false, Mode: store.NodeFailureModeNotify, HasState: true, Phase: store.NodeFailurePhaseRecovering},
		{NodeID: "n", Seen: false, Mode: store.NodeFailureModeNotify, HasState: true, Phase: store.NodeFailurePhaseLost},
	} {
		got, err := core.JudgeNode(ctx, f)
		if err != nil || got != nodefailure.Judge(f) {
			t.Fatalf("facts %+v: got %+v err %v want %+v", f, got, err, nodefailure.Judge(f))
		}
	}
	rs := []nodefailure.Resource{{Kind: store.NodeMoveKindApp, Name: "web"}, {Kind: store.NodeMoveKindDatabase, Name: "db"}, {Kind: store.NodeMoveKindApp, Name: "vol", Volumes: []string{"d"}}}
	steps, err := core.PlanEvacuation(ctx, "n", rs)
	want := nodefailure.ClassifyAll(rs)
	if err != nil || len(steps) != len(want) {
		t.Fatalf("steps %+v err %v", steps, err)
	}
	for i := range want {
		if steps[i] != want[i] {
			t.Fatalf("step %d: %+v want %+v", i, steps[i], want[i])
		}
	}
}

func TestFailingFailoverReturnsErrors(t *testing.T) {
	t.Cleanup(core.Reset)
	d := builtin.New()
	d.Failover = failingFailover{d.Failover}
	core.Set(d)
	if _, err := core.JudgeNode(context.Background(), nodefailure.Facts{}); err == nil {
		t.Fatal("judge error was swallowed")
	}
	if _, err := core.PlanEvacuation(context.Background(), "n", nil); err == nil {
		t.Fatal("plan error was swallowed")
	}
	d.Failover = oddFailover{d.Failover}
	core.Set(d)
	if _, err := core.JudgeNode(context.Background(), nodefailure.Facts{}); err == nil {
		t.Fatal("unknown phase accepted")
	}
}
