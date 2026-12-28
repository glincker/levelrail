package policy

import "testing"

func TestErrorBudgetRule(t *testing.T) {
	slo := func(left float64) *BudgetState {
		return &BudgetState{SLOs: []BudgetSLO{{Name: "availability", Remaining: left}}}
	}
	cases := []struct {
		name  string
		limit float64
		state *BudgetState
		block bool
	}{
		{"no history", 0, nil, false},
		{"no objective", 0, &BudgetState{}, false},
		{"budget left", 0, slo(0.4), false},
		{"spent", 0, slo(0), true},
		{"overspent", 0, slo(-2), true},
		{"under the floor", 50, slo(0.4), true},
		{"over the floor", 30, slo(0.4), false},
		{"server default floor", 0, &BudgetState{MinPercent: 50, SLOs: slo(0.4).SLOs}, true},
		{"unknown", 0, &BudgetState{Unknown: "no telemetry"}, true},
	}
	for _, c := range cases {
		set := Set{RuleRequireErrorBudget: {Mode: ModeEnforce, Limit: c.limit}}
		if got := len(Blocking(Evaluate(set, Subject{Budget: c.state}))) > 0; got != c.block {
			t.Errorf("%s: blocked = %v, want %v", c.name, got, c.block)
		}
	}
	if Validate(Set{RuleRequireErrorBudget: {Mode: ModeEnforce, Limit: 101}}) == nil {
		t.Error("a floor above 100 percent must be rejected")
	}
}
