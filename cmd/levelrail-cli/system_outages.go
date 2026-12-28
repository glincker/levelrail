package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runSystemOutages implements "system outages".
func runSystemOutages(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 723fddc85f4b
	const label = "system outages"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	id := fs.String("id", "", "show the report of one outage")
	runMissed := fs.Bool("run-missed", false, "with --id: run every missed job and backup; lists them unless --yes")
	yes := fs.Bool("yes", false, "with --run-missed: run instead of listing")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system outages [flags]\n\nLists reboots, restarts and uplink losses, and what did not come back.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if *runMissed {
		if *id == "" {
			_, _ = fmt.Fprintln(stderr, "--run-missed needs --id")
			return exitUsage
		}
		out, err := runMissedJobs(ctx, client, *id, *yes)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		if err := renderResult(stdout, of.Format, of.Query, out, func() {
			for _, j := range out.Jobs {
				_, _ = fmt.Fprintf(stdout, "%s: %s\n", j.Job, j.Result)
			}
			if !*yes && len(out.Jobs) > 0 {
				_, _ = fmt.Fprintln(stdout, "nothing was run; repeat with --yes")
			}
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	var res any
	var text func()
	if *id != "" {
		r, err := client.GetOutageRecap(ctx, *id)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		res, text = r, func() {
			_, _ = fmt.Fprintf(stdout, "%s from %s to %s\n", r.Kind, r.StartedAt, r.EndedAt)
			for _, a := range r.AppsNotBack {
				_, _ = fmt.Fprintf(stdout, "app not back: %s\n", a)
				_, _ = fmt.Fprintf(stdout, "  logs: %s logs query %s --since %s --until %s\n", prog, a, r.StartedAt, r.EndedAt)
			}
			for _, t := range r.MissedTasks {
				_, _ = fmt.Fprintf(stdout, "missed task: %s %s (%s)\n", t.App, t.ID, t.Schedule)
			}
			for _, b := range r.MissedBackups {
				_, _ = fmt.Fprintf(stdout, "missed backup: %s (%s)\n", b.Database, b.Schedule)
			}
		}
	} else {
		r, err := client.ListOutages(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s: %w", label, err))
		}
		res, text = r, func() {
			if len(r.Outages) == 0 {
				_, _ = fmt.Fprintln(stdout, "no outages recorded")
			}
			for _, o := range r.Outages {
				_, _ = fmt.Fprintf(stdout, "%s  %s  %s  %ds\n", o.ID, o.Kind, o.StartedAt, o.DurationSeconds)
			}
		}
	}
	if err := renderResult(stdout, of.Format, of.Query, res, text); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

type missedJobResult struct {
	Job    string `json:"job"`
	Result string `json:"result"`
}

type missedRunResult struct {
	Jobs []missedJobResult `json:"jobs"`
}

// runMissedJobs starts each missed job through its normal route; one failure does not stop the rest.
func runMissedJobs(ctx context.Context, client *apiclient.Client, id string, run bool) (missedRunResult, error) {
	out := missedRunResult{Jobs: []missedJobResult{}}
	r, err := client.GetOutageRecap(ctx, id)
	if err != nil {
		return out, err
	}
	add := func(job string, start func() error) {
		result := "would run"
		if run {
			result = "started"
			if err := start(); err != nil {
				result = "failed: " + err.Error()
			}
		}
		out.Jobs = append(out.Jobs, missedJobResult{Job: job, Result: result})
	}
	for _, t := range r.MissedTasks {
		add("task "+t.App+" "+t.ID, func() error {
			_, err := client.RunScheduledTask(ctx, t.App, t.ID)
			return err
		})
	}
	for _, b := range r.MissedBackups {
		add("backup "+b.Database, func() error {
			_, err := client.TriggerBackup(ctx, b.Database, "")
			return err
		})
	}
	return out, nil
}
