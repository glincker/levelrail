package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func appsFindBadReleaseUsage(prog string) string {
	// ref: a1ca44d1f109
	return fmt.Sprintf(`Usage:
  %[1]s apps find-bad-release <app> [flags]   name the release where the app first got worse

Compares restarts, memory kills, failed watches, new error groups and request
errors and latency between recent releases. Read-only: nothing is deployed or
rolled back. The answer is a correlation, not proof.
%[2]s`, prog, commonFlagsHelp)
}

func runAppsFindBadRelease(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseCLICall(prog, "apps find-bad-release", appsFindBadReleaseUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if c.fs.NArg() != 1 {
		_, _ = fmt.Fprint(stderr, appsFindBadReleaseUsage(prog))
		return exitUsage
	}
	app := c.fs.Arg(0)
	res, err := c.client.FindBadRelease(context.Background(), app)
	if err != nil {
		return c.fail(fmt.Errorf("find bad release of app %q: %w", app, err))
	}
	return c.render(res, func() { printBadReleaseReport(stdout, prog, res) })
}

func printBadReleaseReport(w io.Writer, prog string, rep apiclient.BadReleaseReport) {
	_, _ = fmt.Fprintln(w, rep.Summary)
	if len(rep.Releases) > 0 {
		tw := tabwriter.NewWriter(termWriter(w), 0, 4, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "\nDEPLOY\tLIVE FROM\tFOR\tRESTARTS/H\tNEW ERRORS/H\t5XX\tP95\tVERDICT")
		for _, r := range rep.Releases {
			errRate, p95 := "no data", "no data"
			if t := r.Signals.Traffic; t != nil {
				errRate, p95 = fmt.Sprintf("%.1f%%", t.ErrorRate5xx*100), fmt.Sprintf("%.0fms", t.P95Ms)
			}
			restarts, groups := "no data", "no data"
			if c := r.Signals.Restarts; c != nil {
				restarts = fmt.Sprintf("%.2f", c.PerHour)
			}
			if c := r.Signals.NewErrorGroups; c != nil {
				groups = fmt.Sprintf("%.2f", c.PerHour)
			}
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%s\n", safeTerminalText(r.DeployID),
				r.From.Local().Format("2006-01-02 15:04"), (time.Duration(r.WindowSeconds) * time.Second).Round(time.Minute),
				restarts, groups, errRate, p95, strings.ReplaceAll(r.Verdict, "_", " "))
		}
		_ = tw.Flush()
		_, _ = fmt.Fprintln(w)
		for _, r := range rep.Releases {
			why := strings.Join(r.Why, "; ")
			if r.Signals.FailedDeploys > 0 {
				why += fmt.Sprintf("; %d failed deploys while it was live", r.Signals.FailedDeploys)
			}
			_, _ = fmt.Fprintf(w, "%s: %s\n", safeTerminalText(r.DeployID), safeTerminalText(why))
		}
	}
	if c := rep.RollbackCandidate; c != nil {
		_, _ = fmt.Fprintf(w, "\nRollback candidate: %s (%s). To roll back yourself:\n  %s apps deploys rollback-to %s %s\n",
			safeTerminalText(c.DeployID), safeTerminalText(c.Image), prog, safeTerminalText(rep.App), safeTerminalText(c.DeployID))
	}
	for _, n := range rep.Notes {
		_, _ = fmt.Fprintf(w, "note: %s\n", safeTerminalText(n))
	}
}
