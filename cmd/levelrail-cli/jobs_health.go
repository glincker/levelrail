package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func jobsHealthUsage(prog string) string {
	// ref: b0d036a6fd7a
	return fmt.Sprintf(`Usage:
  %[1]s jobs health [--app NAME]                 what recorded runs say about each job's limits
  %[1]s jobs tune <app>/<job> [--yes] [--run]    apply the suggested change after showing old and new
  %[1]s jobs tune <app>/<job> --dry-run          check the change without making it
  %[1]s jobs tune --all [--app NAME]             preview every suggestion, changes nothing

A change applies from the next run; a running job is not stopped. --run starts the
job once after the change, which may send mail or charge money, so it is never implied.
`, prog)
}

func jobsHealthCommand() apiCmd {
	var app string
	return apiCmd{
		label: "jobs health",
		usage: jobsHealthUsage,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&app, "app", "", "only jobs of this app") },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			res, err := c.JobHealth(ctx, app)
			return res, func(w io.Writer) { printJobHealth(w, res) }, err
		},
	}
}

type jobTuneFlags struct {
	app                   string
	all, yes, run, dryRun bool
}

func runJobsTune(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var f jobTuneFlags
	cmd := apiCmd{
		label: "jobs tune",
		usage: jobsHealthUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&f.app, "app", "", "with --all, only jobs of this app")
			fs.BoolVar(&f.all, "all", false, "preview every suggestion, changes nothing")
			fs.BoolVar(&f.yes, "yes", false, "skip the confirmation prompt")
			fs.BoolVar(&f.run, "run", false, "start the job once after the change")
			fs.BoolVar(&f.dryRun, "dry-run", false, "change nothing")
		},
	}
	// The one optional argument is <app>/<job>, given before the flags.
	target := ""
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		target, args = args[0], args[1:]
	}
	cmd.run = func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
		return tuneJobs(ctx, c, target, f, stderr)
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func tuneJobs(ctx context.Context, c *Client, target string, f jobTuneFlags, stderr io.Writer) (any, func(io.Writer), error) {
	app, job, _ := strings.Cut(target, "/")
	switch {
	case f.all && target != "":
		return nil, nil, newValidationError("use <app>/<job> or --all, not both")
	case !f.all && (app == "" || job == ""):
		return nil, nil, newValidationError("name one job as <app>/<job>, or preview with --all")
	case f.all:
		app = f.app
	}
	health, err := c.JobHealth(ctx, app)
	if err != nil {
		return nil, nil, err
	}
	if f.all {
		return health, func(w io.Writer) { printJobHealth(w, health) }, nil
	}
	for _, row := range health.Jobs {
		if row.JobID != job && row.Name != job {
			continue
		}
		if row.Change == nil {
			return nil, nil, newValidationError("nothing to change for %s: %s", target, jobFindingText(row))
		}
		if row.Declared {
			return nil, nil, newValidationError("%s is declared in app.yaml, set %s there", target, jobChangeText(row))
		}
		_, _ = fmt.Fprintf(stderr, "%s: %s (%s, from %d recorded runs)\n", target, jobChangeText(row), jobFindingText(row), row.Runs)
		if !f.dryRun {
			if err := confirmAction(os.Stdin, stderr, "Change this job", f.yes, "--yes"); err != nil {
				return nil, nil, err
			}
		}
		item := apiclient.JobTuneItem{App: row.App, JobID: row.JobID, Field: row.Change.Field, From: row.Change.From, To: row.Change.To, PlanHash: row.PlanHash}
		res, err := c.ApplyJobHealth(ctx, []apiclient.JobTuneItem{item}, f.run, f.dryRun)
		if err != nil {
			return nil, nil, err
		}
		if len(res.Results) == 0 {
			return nil, nil, fmt.Errorf("nothing was changed: the change is waiting for approval")
		}
		if !f.dryRun && res.Applied == 0 {
			return nil, nil, fmt.Errorf("nothing was changed: %s", res.Results[0].Message)
		}
		return res, func(w io.Writer) { printJobTune(w, res) }, nil
	}
	return nil, nil, newValidationError("no job %q on app %q", job, app)
}

func jobChangeText(r apiclient.JobHealthRow) string {
	from := r.Change.From
	if r.Change.Field == "timeout_seconds" && from == "0" {
		from = fmt.Sprintf("default (%d)", r.EffectiveTimeoutSeconds)
	}
	return fmt.Sprintf("%s %s -> %s", r.Change.Field, from, r.Change.To)
}

func jobFindingText(r apiclient.JobHealthRow) string {
	if r.Error != "" {
		return r.Error
	}
	if r.Finding == "" {
		return "no finding"
	}
	text := strings.ReplaceAll(r.Finding, "_", " ")
	if r.Note != "" {
		text += ", " + strings.ReplaceAll(r.Note, "_", " ")
	}
	return text
}

func printJobHealth(out io.Writer, h apiclient.JobHealth) {
	if len(h.Jobs) == 0 {
		_, _ = fmt.Fprintln(out, "no scheduled jobs")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tJOB\tRUNS\tSINCE\tMEDIAN\tP95\tLONGEST\tFINDING\tSUGGESTED")
	for _, r := range h.Jobs {
		since, next := "-", "-"
		if r.From != nil {
			since = r.From.Format("2006-01-02 15:04")
		}
		if r.Change != nil {
			next = jobChangeText(r)
			if r.Declared {
				next += " (in app.yaml)"
			}
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%d\t%s\t%s\t%s\t%s\t%s\t%s\n", r.App, r.Name, r.Runs, since,
			msText(r.MedianMS), msText(r.P95MS), msText(r.LongestMS), jobFindingText(r), next)
	}
	_ = tw.Flush()
	if h.Truncated {
		_, _ = fmt.Fprintln(out, "the list was cut, use --app to see the rest")
	}
	_, _ = fmt.Fprintf(out, "a change needs at least %d recorded runs\n", h.MinRuns)
}

func msText(ms int64) string {
	return (time.Duration(ms) * time.Millisecond).Round(time.Second).String()
}

func printJobTune(out io.Writer, res apiclient.JobTuneApplied) {
	for _, r := range res.Results {
		_, _ = fmt.Fprintf(out, "%s/%s %s %s -> %s: %s", r.App, r.JobID, r.Field, r.From, r.To, r.Status)
		if r.Message != "" {
			_, _ = fmt.Fprintf(out, " (%s)", r.Message)
		}
		if r.RunStarted {
			_, _ = fmt.Fprint(out, ", run started")
		}
		_, _ = fmt.Fprintln(out)
	}
}
