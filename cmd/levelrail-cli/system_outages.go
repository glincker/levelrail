package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemOutages implements "system outages".
func runSystemOutages(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	const label = "system outages"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	id := fs.String("id", "", "show the report of one outage")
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
