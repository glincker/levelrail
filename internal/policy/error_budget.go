package policy

import (
	"fmt"
	"strings"
)

// BudgetState is what the error budget rule judges: each of the app's SLOs with the share of budget it has left.
type BudgetState struct {
	SLOs []BudgetSLO
	// MinPercent is the default floor, used when the rule sets no limit.
	MinPercent float64
	// Unknown says why the budget could not be read, which refuses the release.
	Unknown string
}

// BudgetSLO is one objective; Remaining is a fraction, 1 untouched and 0 or less spent.
type BudgetSLO struct {
	Name      string
	Remaining float64
}

const budgetNext = "Fix the failing requests or roll back, then deploy again once the budget recovers. A release that fixes the cause can be sent with a policy override and a reason."

// evalErrorBudget passes a nil state (a plan or preflight has no request history) and fails closed on an unknown one.
func evalErrorBudget(r Rule, s Subject) []Violation {
	// ref: 94d3270ee2ad
	st := s.Budget
	if st == nil {
		return nil
	}
	refuse := func(msg, next string) []Violation {
		return []Violation{{Code: CodeErrorBudgetSpent, Message: msg, NextAction: next}}
	}
	if st.Unknown != "" {
		return refuse("the error budget is unknown: "+st.Unknown, "Fix that, then deploy again.")
	}
	floor := st.MinPercent
	if r.Limit > 0 {
		floor = r.Limit
	}
	var low []string
	for _, o := range st.SLOs {
		left := o.Remaining * 100
		if left <= 0 || left < floor {
			low = append(low, fmt.Sprintf("%s (%.1f%% left)", o.Name, max(left, 0)))
		}
	}
	if len(low) == 0 {
		return nil
	}
	msg := "the error budget is spent for: "
	if floor > 0 {
		msg = fmt.Sprintf("less than %g%% of the error budget is left for: ", floor)
	}
	return refuse(msg+strings.Join(low, ", "), budgetNext)
}
