// Package agentundo plans how to reverse one agent session. It does no I/O and runs nothing.
package agentundo

import (
	"cmp"
	"slices"
	"time"
)

// Resource identifies what a step or change touched. Both fields are required.
type Resource struct {
	Kind string
	Name string
}

func (r Resource) known() bool { return r.Kind != "" && r.Name != "" }

// Op says what a step did. The zero value is OpOther.
type Op int

// Operations the planner treats differently.
const (
	OpOther Op = iota
	// OpDeploy is a deploy or a rollback.
	OpDeploy
	OpDelete
)

// Reversal values, matching those of the agent session plan.
const (
	ReversalExact        = "exact"
	ReversalRestorePoint = "restore point"
	ReversalNone         = "none"
)

// Step is one change made in the session. It carries no request data, so no secret can pass through.
type Step struct {
	At       time.Time
	Resource Resource
	Op       Op
	Reversal string
}

// Change is a change made outside the session. An unknown Resource may have touched anything.
type Change struct {
	At       time.Time
	Resource Resource
}

// Input is what Plan needs. Steps are newest first, which settles equal timestamps.
type Input struct {
	Steps []Step
	// Later holds every change outside the session since its first step.
	Later []Change
	// LaterComplete must be true when Later is the whole list; otherwise everything is blocked.
	LaterComplete bool
}

// Reason says why a step is not reversed.
type Reason string

// Reasons a step is blocked.
const (
	ReasonIncompleteHistory Reason = "the list of later changes is incomplete"
	ReasonUnknownResource   Reason = "what this step changed is unknown"
	ReasonUnknownTime       Reason = "the order of changes to this resource is unknown"
	ReasonLaterChange       Reason = "someone else changed this resource afterwards"
	ReasonUnattributed      Reason = "a later change could not be matched to a resource"
	ReasonIrreversible      Reason = "nothing recorded can reverse this step"
	ReasonNoStartState      Reason = "the state before the session has no restore point"
	ReasonReused            Reason = "the resource was changed again after being deleted"
	ReasonDeleted           Reason = "the resource was deleted and cannot be brought back"
)

// Action is one reversal to run. Step indexes Input.Steps and names the reversal to use.
type Action struct {
	Step     int
	Resource Resource
	Reversal string
	// Covers lists every step this action reverses, Step included.
	Covers []int
}

// Blocked is a step that will not be reversed.
type Blocked struct {
	Step     int
	Resource Resource
	Reason   Reason
}

// Result holds the actions in the order to run them, newest first, and the blocked steps.
type Result struct {
	Actions []Action
	Blocked []Blocked
}

// Plan decides what can be reversed safely. Anything in doubt is blocked.
func Plan(in Input) Result {
	// ref: cfe26f259449
	var res Result
	block := func(reason Reason, idx ...int) {
		for _, i := range idx {
			res.Blocked = append(res.Blocked, Blocked{Step: i, Resource: in.Steps[i].Resource, Reason: reason})
		}
	}

	byResource := map[Resource][]int{}
	var order []Resource
	for i, s := range in.Steps {
		switch {
		case !in.LaterComplete:
			block(ReasonIncompleteHistory, i)
		case !s.Resource.known():
			block(ReasonUnknownResource, i)
		default:
			if _, ok := byResource[s.Resource]; !ok {
				order = append(order, s.Resource)
			}
			byResource[s.Resource] = append(byResource[s.Resource], i)
		}
	}

	// newest sorts before: later time first, then lower index.
	newest := func(a, b int) int {
		return cmp.Or(in.Steps[b].At.Compare(in.Steps[a].At), cmp.Compare(a, b))
	}
	for _, r := range order {
		idx := byResource[r]
		slices.SortFunc(idx, newest)
		if reason := conflict(in, r, idx); reason != "" {
			block(reason, idx...)
			continue
		}
		planResource(in.Steps, r, idx, &res, block)
	}

	slices.SortFunc(res.Actions, func(a, b Action) int { return newest(a.Covers[0], b.Covers[0]) })
	slices.SortFunc(res.Blocked, func(a, b Blocked) int { return newest(a.Step, b.Step) })
	return res
}

// conflict returns why no step on r may be touched, or "". idx is newest first.
func conflict(in Input, r Resource, idx []int) Reason {
	for _, i := range idx {
		if in.Steps[i].At.IsZero() {
			return ReasonUnknownTime
		}
	}
	first := in.Steps[idx[len(idx)-1]].At
	var reason Reason
	for _, c := range in.Later {
		if !c.At.IsZero() && c.At.Before(first) {
			continue
		}
		if c.Resource == r {
			return ReasonLaterChange
		}
		if !c.Resource.known() {
			reason = ReasonUnattributed
		}
	}
	return reason
}

// planResource adds at most one restore and one rollback for r. idx is newest first.
func planResource(steps []Step, r Resource, idx []int, res *Result, block func(Reason, ...int)) {
	deleted := slices.ContainsFunc(idx, func(i int) bool { return steps[i].Op == OpDelete })
	if deleted {
		head := idx[0]
		tied := len(idx) > 1 && steps[idx[1]].At.Equal(steps[head].At)
		repeated := slices.ContainsFunc(idx[1:], func(i int) bool { return steps[i].Op == OpDelete })
		if steps[head].Op != OpDelete || tied || repeated {
			block(ReasonReused, idx...)
			return
		}
		if steps[head].Reversal != ReversalRestorePoint {
			block(ReasonIrreversible, head)
			block(ReasonDeleted, idx[1:]...)
			return
		}
		res.Actions = append(res.Actions, Action{Step: head, Resource: r, Reversal: ReversalRestorePoint, Covers: []int{head}})
		idx = idx[1:]
	}

	var deploys []int
	for _, i := range idx {
		if steps[i].Op == OpDeploy {
			deploys = append(deploys, i)
		} else {
			block(ReasonIrreversible, i)
		}
	}
	if len(deploys) == 0 {
		return
	}
	// Only the oldest deploy's rollback reaches the state before the session.
	oldest := deploys[len(deploys)-1]
	for _, i := range deploys {
		if steps[i].At.Equal(steps[oldest].At) && steps[i].Reversal != ReversalExact {
			block(ReasonNoStartState, deploys...)
			return
		}
	}
	res.Actions = append(res.Actions, Action{Step: oldest, Resource: r, Reversal: ReversalExact, Covers: deploys})
}
