package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/iac"
)

// checkSummaryFlags keeps --summary a read only plan in one output format.
func checkSummaryFlags(af *applyFlags, jsonOut bool) error {
	// ref: a169f7e33cf1
	switch {
	case jsonOut:
		return newValidationError("--summary prints markdown; it cannot be combined with --json")
	case *af.planFile != "":
		return newValidationError("--summary changes nothing; it cannot be combined with --plan")
	case *af.serverSide.on:
		return newValidationError("--summary is not supported with --server-side")
	}
	return nil
}

// printPlanSummary writes plan as markdown. It prints the same redacted fields
// as printPlan, fenced so no value can render as markup or mention anyone.
func printPlanSummary(w io.Writer, p iac.Plan) {
	s := p.Summary
	_, _ = fmt.Fprint(w, "### Plan\n\n| Create | Update | Delete | Unchanged | Errors |\n| ---: | ---: | ---: | ---: | ---: |\n")
	_, _ = fmt.Fprintf(w, "| %d | %d | %d | %d | %d |\n\n", s.Create, s.Update, s.Delete, s.Noop, s.Error)
	var b strings.Builder
	for _, warn := range p.Warnings {
		_, _ = fmt.Fprintf(&b, "warning: %s\n", warn)
	}
	changed := p
	changed.Summary = iac.Summary{}
	var detail strings.Builder
	printPlan(&detail, changed)
	// Drop printPlan's count header, the table above replaces it.
	if _, body, ok := strings.Cut(detail.String(), "\n\n"); ok {
		b.WriteString(body)
	}
	if b.Len() == 0 {
		_, _ = fmt.Fprintln(w, "No changes.")
		return
	}
	fence := "```"
	for strings.Contains(b.String(), fence) {
		fence += "`"
	}
	_, _ = fmt.Fprintf(w, "%s\n%s\n%s\n", fence, strings.TrimRight(b.String(), "\n"), fence)
}
