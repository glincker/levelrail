package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"
)

// exitDrift is returned when at least one finding exists, as diff does.
const exitDrift = 2

func driftUsage(prog string) string {
	// ref: ba716e730386
	return fmt.Sprintf(`Usage:
  %[1]s drift [--app A] [flags]       saved changes not yet live and proxy routes that differ, exit 2 when any
  %[1]s drift fix <id> [flags]        clear one finding using the action it names

%[2]s`, prog, commonFlagsHelp)
}

func runDrift(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && args[0] == "fix" {
		return runDriftFix(prog, args[1:], stdout, stderr, lookupEnv)
	}
	var app *string
	c, code, ok := parseCLICall(prog, "drift", driftUsage(prog), args, stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		app = fs.String("app", "", "only this app")
	})
	if !ok {
		return code
	}
	report, err := c.client.Drift(context.Background(), *app)
	if err != nil {
		return c.fail(err)
	}
	code = c.render(report, func() {
		if len(report.Findings) == 0 {
			_, _ = fmt.Fprintf(c.stdout, "no drift: %d app(s) and %d route(s) checked\n", report.AppsChecked, report.RoutesChecked)
			return
		}
		for _, f := range report.Findings {
			line := fmt.Sprintf("%s  %s %s  %s", f.ID, f.Kind, f.Resource, f.Explanation)
			if len(f.Keys) > 0 {
				line += " (" + strings.Join(f.Keys, ", ") + ")"
			}
			if f.Detail != "" {
				line += " " + f.Detail
			}
			if f.Fix != nil {
				line += "  [fixable]"
			}
			_, _ = fmt.Fprintln(c.stdout, line)
		}
	})
	if code == exitOK && len(report.Findings) > 0 {
		return exitDrift
	}
	return code
}

func runDriftFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var id string
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		id, args = args[0], args[1:]
	}
	c, code, ok := parseCLICall(prog, "drift fix", driftUsage(prog), args, stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	if id == "" {
		return c.invalid("pass the finding id shown by %s drift", prog)
	}
	ctx := context.Background()
	// Read again so a finding that already cleared is refused, not replayed.
	report, err := c.client.Drift(ctx, "")
	if err != nil {
		return c.fail(err)
	}
	for _, f := range report.Findings {
		if f.ID != id {
			continue
		}
		if f.Fix == nil {
			return c.invalid("finding %s has no automatic fix: %s", id, f.Explanation)
		}
		if err := c.client.FixDrift(ctx, *f.Fix); err != nil {
			return c.fail(err)
		}
		return c.render(f, func() {
			_, _ = fmt.Fprintf(c.stdout, "fix started for %s %s\n", f.Kind, f.Resource)
		})
	}
	return c.invalid("no finding %s: it may already be cleared, run %s drift", id, prog)
}
