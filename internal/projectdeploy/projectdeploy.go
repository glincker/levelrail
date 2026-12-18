// Package projectdeploy orders and runs a whole project's services as one unit:
// start-after order for deploys, the reverse for rollbacks, with compensation on failure.
package projectdeploy

import (
	"context"
	"fmt"
	"time"

	"github.com/glincker/levelrail/internal/startorder"
)

// Action says whether a run moves services forward or back.
type Action string

// The two project wide actions.
const (
	ActionDeploy   Action = "deploy"
	ActionRollback Action = "rollback"
)

// Step is one service in a plan. Databases are waited on, never deployed.
type Step struct {
	Ref    string `json:"ref"`
	Kind   string `json:"kind"`
	Name   string `json:"name"`
	Level  int    `json:"level"`
	Action string `json:"action"`
	// Changes is filled by the API for a dry run; key names only, never values.
	Changes *StepChanges `json:"changes,omitempty"`
}

// ValueChange is a before and after of one non secret field.
type ValueChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// StepChanges is what a deploy of one service would change.
type StepChanges struct {
	Image      *ValueChange `json:"image,omitempty"`
	Ports      *ValueChange `json:"ports,omitempty"`
	EnvAdded   []string     `json:"env_added,omitempty"`
	EnvRemoved []string     `json:"env_removed,omitempty"`
	EnvChanged []string     `json:"env_changed,omitempty"`
}

// Executor does the per service work, so the run logic stays free of HTTP and stores.
type Executor interface {
	Deploy(ctx context.Context, name string) error
	Rollback(ctx context.Context, name string) error
	WaitHealthy(ctx context.Context, ref startorder.Ref, timeout time.Duration) error
}

// Outcome is one finished or failed step of a run.
type Outcome struct {
	Ref    string `json:"ref"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

// Result reports a run: what moved, what failed and what was undone.
type Result struct {
	Action     Action    `json:"action"`
	Steps      []Outcome `json:"steps"`
	Failed     string    `json:"failed,omitempty"`
	RolledBack []string  `json:"rolled_back,omitempty"`
	OK         bool      `json:"ok"`
}

// Order returns refs so every service follows what it starts after, or a cycle error.
// A rollback walks the same order backwards, so dependents move before what they use.
func Order(nodes []startorder.Ref, g startorder.Graph, action Action) ([]Step, error) {
	// ref: be2be3fccded
	for _, n := range nodes {
		if err := g.CycleFrom(n); err != nil {
			return nil, err
		}
	}
	levels := g.StartLevels(nodes)
	var steps []Step
	for i, level := range levels {
		for _, ref := range level {
			steps = append(steps, Step{Ref: ref.String(), Kind: string(ref.Kind), Name: ref.Name, Level: i, Action: stepAction(ref, action)})
		}
	}
	if action == ActionRollback {
		for i, j := 0, len(steps)-1; i < j; i, j = i+1, j-1 {
			steps[i], steps[j] = steps[j], steps[i]
		}
	}
	return steps, nil
}

func stepAction(ref startorder.Ref, action Action) string {
	if ref.Kind == startorder.KindDatabase {
		return "wait"
	}
	return string(action)
}

// Run walks steps, waits for each service to be healthy before the next and stops on the first
// failure. A failed deploy rolls back the services it already moved, newest first.
func Run(ctx context.Context, steps []Step, action Action, ex Executor, timeout time.Duration) Result {
	res := Result{Action: action}
	var moved []Step
	for _, s := range steps {
		ref := startorder.Ref{Kind: startorder.Kind(s.Kind), Name: s.Name}
		if err := runStep(ctx, s, ex, ref, timeout); err != nil {
			res.Steps = append(res.Steps, Outcome{Ref: s.Ref, Status: "failed", Error: err.Error()})
			res.Failed = s.Ref
			if action == ActionDeploy {
				res.RolledBack = undo(ctx, moved, ex, &res)
			}
			return res
		}
		res.Steps = append(res.Steps, Outcome{Ref: s.Ref, Status: "ok"})
		if s.Action == string(action) {
			moved = append(moved, s)
		}
	}
	res.OK = true
	return res
}

func runStep(ctx context.Context, s Step, ex Executor, ref startorder.Ref, timeout time.Duration) error {
	switch s.Action {
	case string(ActionDeploy):
		if err := ex.Deploy(ctx, s.Name); err != nil {
			return fmt.Errorf("deploy: %w", err)
		}
	case string(ActionRollback):
		if err := ex.Rollback(ctx, s.Name); err != nil {
			return fmt.Errorf("rollback: %w", err)
		}
	}
	if err := ex.WaitHealthy(ctx, ref, timeout); err != nil {
		return fmt.Errorf("health: %w", err)
	}
	return nil
}

func undo(ctx context.Context, moved []Step, ex Executor, res *Result) []string {
	var done []string
	for i := len(moved) - 1; i >= 0; i-- {
		if err := ex.Rollback(ctx, moved[i].Name); err != nil {
			res.Steps = append(res.Steps, Outcome{Ref: moved[i].Ref, Status: "rollback_failed", Error: err.Error()})
			continue
		}
		done = append(done, moved[i].Ref)
	}
	return done
}
