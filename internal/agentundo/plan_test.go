package agentundo

import (
	"reflect"
	"testing"
	"time"
)

var (
	web = Resource{Kind: "app", Name: "web"}
	db  = Resource{Kind: "database", Name: "main"}
)

func at(minute int) time.Time { return time.Date(2026, 1, 1, 12, minute, 0, 0, time.UTC) }

func deploy(minute int, reversal string) Step {
	return Step{At: at(minute), Resource: web, Op: OpDeploy, Reversal: reversal}
}

func del(r Resource, reversal string) Step {
	return Step{At: at(2), Resource: r, Op: OpDelete, Reversal: reversal}
}

func TestPlan(t *testing.T) {
	other := Step{At: at(3), Resource: web, Reversal: ReversalNone}
	tests := []struct {
		name    string
		steps   []Step
		later   []Change
		actions []Action
		blocked map[int]Reason
	}{
		{name: "empty"},
		{
			name:  "newest first across resources",
			steps: []Step{deploy(1, ReversalExact), del(db, ReversalRestorePoint)},
			actions: []Action{
				{Step: 1, Resource: db, Reversal: ReversalRestorePoint, Covers: []int{1}},
				{Step: 0, Resource: web, Reversal: ReversalExact, Covers: []int{0}},
			},
		},
		{
			name:    "deploys collapse to the oldest rollback",
			steps:   []Step{deploy(3, ReversalNone), deploy(2, ReversalExact), deploy(1, ReversalExact)},
			actions: []Action{{Step: 2, Resource: web, Reversal: ReversalExact, Covers: []int{0, 1, 2}}},
		},
		{
			name:    "oldest deploy has no restore point",
			steps:   []Step{deploy(2, ReversalExact), deploy(1, ReversalNone)},
			blocked: map[int]Reason{0: ReasonNoStartState, 1: ReasonNoStartState},
		},
		{
			name:  "restore runs before the rollback",
			steps: []Step{del(web, ReversalRestorePoint), deploy(1, ReversalExact)},
			actions: []Action{
				{Step: 0, Resource: web, Reversal: ReversalRestorePoint, Covers: []int{0}},
				{Step: 1, Resource: web, Reversal: ReversalExact, Covers: []int{1}},
			},
		},
		{
			name:    "irreversible delete blocks older steps",
			steps:   []Step{del(web, ReversalNone), deploy(1, ReversalExact)},
			blocked: map[int]Reason{0: ReasonIrreversible, 1: ReasonDeleted},
		},
		{
			name:    "name reused after delete",
			steps:   []Step{deploy(3, ReversalExact), del(web, ReversalRestorePoint)},
			blocked: map[int]Reason{0: ReasonReused, 1: ReasonReused},
		},
		{
			name:    "other step is listed, deploy still reverses",
			steps:   []Step{other, deploy(1, ReversalExact)},
			actions: []Action{{Step: 1, Resource: web, Reversal: ReversalExact, Covers: []int{1}}},
			blocked: map[int]Reason{0: ReasonIrreversible},
		},
		{
			name:    "someone else changed it between two steps",
			steps:   []Step{deploy(5, ReversalExact), deploy(1, ReversalExact)},
			later:   []Change{{At: at(3), Resource: web}},
			blocked: map[int]Reason{0: ReasonLaterChange, 1: ReasonLaterChange},
		},
		{
			name:    "change before the session or elsewhere is no conflict",
			steps:   []Step{deploy(2, ReversalExact)},
			later:   []Change{{At: at(1), Resource: web}, {At: at(3), Resource: db}},
			actions: []Action{{Step: 0, Resource: web, Reversal: ReversalExact, Covers: []int{0}}},
		},
		{
			name:    "unmatched later change",
			steps:   []Step{deploy(2, ReversalExact)},
			later:   []Change{{At: at(3)}},
			blocked: map[int]Reason{0: ReasonUnattributed},
		},
		{
			name:    "unknown resource and unknown time",
			steps:   []Step{{At: at(2), Op: OpDeploy, Reversal: ReversalExact}, {Resource: web, Op: OpDeploy, Reversal: ReversalExact}},
			blocked: map[int]Reason{0: ReasonUnknownResource, 1: ReasonUnknownTime},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Plan(Input{Steps: tt.steps, Later: tt.later, LaterComplete: true})
			if !reflect.DeepEqual(got.Actions, tt.actions) {
				t.Errorf("actions = %+v, want %+v", got.Actions, tt.actions)
			}
			var blocked map[int]Reason
			for _, b := range got.Blocked {
				if blocked == nil {
					blocked = map[int]Reason{}
				}
				blocked[b.Step] = b.Reason
			}
			if len(got.Blocked) != len(tt.blocked) || !reflect.DeepEqual(blocked, tt.blocked) {
				t.Errorf("blocked = %+v, want %+v", got.Blocked, tt.blocked)
			}
		})
	}
}

func TestPlanIncompleteHistoryBlocksAll(t *testing.T) {
	got := Plan(Input{Steps: []Step{deploy(1, ReversalExact)}})
	if len(got.Actions) != 0 || len(got.Blocked) != 1 || got.Blocked[0].Reason != ReasonIncompleteHistory {
		t.Fatalf("got %+v", got)
	}
}
