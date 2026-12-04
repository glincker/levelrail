package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/iac"
)

// printPlanEstimate renders the advisory cost delta and capacity verdict.
func printPlanEstimate(w io.Writer, e *iac.PlanEstimate) {
	// ref: 2b9bd82f570e
	if e == nil {
		return
	}
	_, _ = fmt.Fprintln(w, "\nEstimated monthly cost change (reference rates, not a bill):")
	for _, c := range e.Cost {
		_, _ = fmt.Fprintf(w, "  %s: %+.2f USD (%.2f to %.2f)\n", c.Label, c.DeltaUSD, c.BeforeUSD, c.AfterUSD)
	}
	label := "Capacity"
	if e.Capacity.Verdict == iac.VerdictShort {
		label = "warning: capacity"
	}
	_, _ = fmt.Fprintf(w, "%s: %s (%s)\n", label, strings.ReplaceAll(e.Capacity.Verdict, "_", " "), e.Capacity.Message)
	if len(e.Capacity.Nodes) > 0 {
		_, _ = fmt.Fprintf(w, "  placed on: %s\n", strings.Join(e.Capacity.Nodes, ", "))
	}
	if len(e.Unsized) > 0 {
		_, _ = fmt.Fprintf(w, "Not priced or checked (no CPU and memory limits): %s\n", strings.Join(e.Unsized, ", "))
	}
}
