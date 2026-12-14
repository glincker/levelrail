package cloudflarehub

import (
	"context"
	"fmt"
	"reflect"
	"sort"
)

// FieldChange is one field that differs between the current and the wanted state.
type FieldChange struct {
	Field  string `json:"field"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

// Plan is what a write would change. Every console write endpoint can return it without calling Cloudflare.
type Plan struct {
	Resource string         `json:"resource"`
	ID       string         `json:"id"`
	Action   string         `json:"action"`
	Before   map[string]any `json:"before"`
	After    map[string]any `json:"after"`
	Diff     []FieldChange  `json:"diff"`
	// Critical plans need a step-up proof before they apply; Reason says why.
	Critical bool   `json:"critical"`
	Reason   string `json:"reason,omitempty"`
}

// Outcome is the answer of a write endpoint: the plan, whether it was applied, and the result.
type Outcome struct {
	Plan    Plan `json:"plan"`
	DryRun  bool `json:"dry_run"`
	Applied bool `json:"applied"`
	Result  any  `json:"result,omitempty"`
}

// BuildPlan diffs before against the wanted fields. Only fields in want are compared.
func BuildPlan(resource, id, action string, before, want map[string]any) Plan {
	// ref: 0f955d364bc1
	p := Plan{Resource: resource, ID: id, Action: action, Before: before, After: map[string]any{}, Diff: []FieldChange{}}
	for k, v := range before {
		p.After[k] = v
	}
	keys := make([]string, 0, len(want))
	for k := range want {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		p.After[k] = want[k]
		if !reflect.DeepEqual(before[k], want[k]) {
			p.Diff = append(p.Diff, FieldChange{Field: k, Before: before[k], After: want[k]})
		}
	}
	return p
}

// Run returns the plan for a dry run without calling apply; otherwise it applies and returns the result.
func Run(ctx context.Context, p Plan, dryRun bool, apply func(context.Context) (any, error)) (Outcome, error) {
	if dryRun {
		return Outcome{Plan: p, DryRun: true}, nil
	}
	res, err := apply(ctx)
	if err != nil {
		return Outcome{Plan: p}, fmt.Errorf("apply %s %s: %w", p.Resource, p.ID, err)
	}
	return Outcome{Plan: p, Applied: true, Result: res}, nil
}
