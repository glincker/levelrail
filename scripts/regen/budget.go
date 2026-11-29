package main

import (
	"context"
	"fmt"
	"io"
	"regexp"
	"strings"
)

const (
	faninBudgetFile = "scripts/fanin-budget.txt"
	perfBudgetFile  = "scripts/perf-budget.txt"
	raiseReminder   = "Raising a budget needs owner approval and a reason in the PR; prefer lowering the measured value."
)

var (
	faninFail = regexp.MustCompile(`^fan-in over budget: (\S+) has (\d+) dependents \(budget (\d+)\)$`)
	perfFail  = regexp.MustCompile(`^perf budget exceeded: (\S+) is (\S+) \(budget (\S+)\)$`)
)

// budgetFailure is one over-budget line parsed from a checker's own output.
type budgetFailure struct {
	Key, Measured, Limit string
}

func parseFailures(re *regexp.Regexp, output string) []budgetFailure {
	var fs []budgetFailure
	for _, l := range strings.Split(output, "\n") {
		if m := re.FindStringSubmatch(strings.TrimSpace(l)); m != nil {
			fs = append(fs, budgetFailure{m[1], m[2], m[3]})
		}
	}
	return fs
}

// topFanin returns the checker's own "top fan-in:" block, its list of largest contributors.
func topFanin(output string) []string {
	var top []string
	in := false
	for _, l := range strings.Split(output, "\n") {
		switch {
		case strings.HasPrefix(l, "top fan-in:"):
			in = true
		case in && strings.TrimSpace(l) != "":
			top = append(top, "  "+strings.TrimSpace(l))
		}
	}
	return top
}

// explainBudgets runs the two human-edited budget checkers and says what to edit. It never writes.
func explainBudgets(ctx context.Context, root string, out io.Writer) int {
	r := &Runner{root: root}
	failing := 0

	fo, ferr := r.exec(ctx, root, []string{"bash", "scripts/check-fanin.sh"})
	fails := parseFailures(faninFail, fo)
	topLines := topFanin(fo)
	for _, f := range fails {
		failing++
		_, _ = fmt.Fprintf(out, "fan-in budget: %s has %s dependents, budget %s\n", f.Key, f.Measured, f.Limit)
		_, _ = fmt.Fprintf(out, "  edit: %s\n  if the owner decides to raise it, the line is: %s %s\n", faninBudgetFile, f.Key, f.Measured)
		_, _ = fmt.Fprintf(out, "  (a package without a line uses FANIN_DEFAULT_MAX, default 20; add the line above to give it a budget)\n")
	}
	if len(fails) > 0 && len(topLines) > 0 {
		_, _ = fmt.Fprintf(out, "  largest fan-in, from scripts/check-fanin.sh:\n%s\n", strings.Join(topLines, "\n"))
	}
	if ferr != nil && len(fails) == 0 {
		failing++
		_, _ = fmt.Fprintf(out, "fan-in checker failed without a budget line:\n%s\n", firstLines(fo, 8))
	}

	po, perr := r.exec(ctx, root, []string{"bash", "scripts/check-perf-budget.sh"})
	pfails := parseFailures(perfFail, po)
	for _, f := range pfails {
		failing++
		_, _ = fmt.Fprintf(out, "perf budget: %s is %s, budget %s\n", f.Key, f.Measured, f.Limit)
		_, _ = fmt.Fprintf(out, "  edit: %s\n  if the owner decides to raise it, the line is: %s %s\n", perfBudgetFile, f.Key, f.Measured)
	}
	if perr != nil && len(pfails) == 0 {
		failing++
		_, _ = fmt.Fprintf(out, "perf checker failed without a budget line:\n%s\n", firstLines(po, 8))
	}

	if failing == 0 {
		_, _ = fmt.Fprintln(out, "regen: fan-in and perf budgets are within their limits")
		return 0
	}
	_, _ = fmt.Fprintln(out, raiseReminder)
	return 1
}
