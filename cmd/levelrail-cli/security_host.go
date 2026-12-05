package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSecurityHost implements "security host [plan]". It only reads and prints.
func runSecurityHost(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6e19207de89e
	plan := len(args) > 0 && args[0] == "plan"
	if plan {
		args = args[1:]
	}
	client, fs, jsonOut, of, code, ok := securityCommand(prog, "security host", "print the checks and plan as JSON to stdout and nothing else", args, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if fs.NArg() != 0 {
		_, _ = fmt.Fprintf(stderr, "%s: security host takes only the optional word plan\n", prog)
		return exitUsage
	}
	h, err := client.GetHostHardening(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("security host: %w", err))
	}
	render := func() { printHostChecks(stdout, prog, h) }
	if plan {
		render = func() { printHostPlan(stdout, h) }
	}
	if err := renderResult(stdout, of.Format, of.Query, h, render); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

const hostUnavailable = "Server checks are not available on this install."

func printHostChecks(w io.Writer, prog string, h apiclient.HostHardening) {
	if !h.Available || h.Report == nil {
		_, _ = fmt.Fprintln(w, hostUnavailable)
		return
	}
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STATUS\tCHECK\tREASON\tSOURCE")
	for _, c := range h.Report.Checks {
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", c.Status, c.ID, c.Reason, c.Source)
	}
	_ = tw.Flush()
	if h.Plan != nil && len(h.Plan.Steps) > 0 {
		_, _ = fmt.Fprintf(w, "\nSee the fix steps with: %s security host plan\n", prog)
	}
}

func printHostPlan(w io.Writer, h apiclient.HostHardening) {
	if !h.Available || h.Plan == nil {
		_, _ = fmt.Fprintln(w, hostUnavailable)
		return
	}
	if len(h.Plan.Steps) == 0 {
		_, _ = fmt.Fprintln(w, "No fix steps are needed.")
		return
	}
	_, _ = fmt.Fprintln(w, "Preview only, nothing is applied.")
	if h.Plan.LockoutRisk {
		_, _ = fmt.Fprintf(w, "WARNING: %s\n", h.Plan.Warning)
	}
	for i, s := range h.Plan.Steps {
		_, _ = fmt.Fprintf(w, "\n%d. %s\n", i+1, s.Title)
		for _, c := range s.Commands {
			_, _ = fmt.Fprintf(w, "     %s\n", c)
		}
	}
}
