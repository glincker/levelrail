package main

import (
	"fmt"
	"io"
	"strings"
	"unicode"

	"github.com/glincker/levelrail/internal/apiclient"
)

func printTestReport(out io.Writer, r *apiclient.PipelineTestReport) {
	// ref: 0fee119ca8ea
	if r == nil {
		return
	}
	_, _ = fmt.Fprintf(out, "    tests: %d total, %d failed, %d errors, %d skipped (%d files)\n", r.Total, r.Failed, r.Errored, r.Skipped, r.Files)
	if r.Truncated {
		_, _ = fmt.Fprintln(out, "    tests: incomplete, over a report limit")
	}
	for _, f := range r.Failures {
		msg, _, _ := strings.Cut(f.Message, "\n")
		_, _ = fmt.Fprintf(out, "      %s %s: %s\n", f.Kind, terminalSafe(strings.TrimSpace(f.Class+" "+f.Name)), terminalSafe(msg))
	}
	for _, w := range r.Warnings {
		_, _ = fmt.Fprintf(out, "      warning: %s\n", terminalSafe(w))
	}
}

// terminalSafe drops control characters: report text comes from the code under test.
func terminalSafe(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.Is(unicode.Bidi_Control, r) {
			return ' '
		}
		return r
	}, s)
}
