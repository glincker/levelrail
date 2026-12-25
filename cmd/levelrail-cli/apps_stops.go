package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// stopsFixPoll and stopsFixTimeout bound how long the CLI follows a running check.
var (
	stopsFixPoll    = 2 * time.Second
	stopsFixTimeout = time.Hour
)

// stopsFixImpact is the same warning the dashboard and docs give.
const stopsFixImpact = "The container is replaced twice, three times if the old value is put back. An app with one replica is unavailable while it is replaced."

var errStopNotFixed = errors.New("the fix did not end in a clean stop")

func runAppsStops(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2350049e1a9e
	if len(args) > 0 && args[0] == "fix" {
		return runAppsStopsFix(prog, args[1:], stdout, stderr, lookupEnv)
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps stops", "print the stop report as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps stops [name] [flags]\n  %s apps stops fix <name>|--all [--dry-run] [--yes]\n\nShows which apps are killed when they are stopped, and why.\n\nFlags:\n", prog, prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	if fs.NArg() > 0 {
		st, err := client.GetAppStops(ctx, fs.Arg(0))
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("get stops of app %q: %w", fs.Arg(0), err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, st, func() { printAppStops(stdout, st) })
	}
	items, err := client.ListStops(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list stops: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, items, func() {
		for _, st := range items {
			_, _ = fmt.Fprintf(stdout, "%s: %s\n", st.App, stopsLine(st))
		}
	})
}

// stopsLine never calls an unmeasured app clean.
func stopsLine(st apiclient.AppStops) string {
	switch st.State {
	case "forced":
		return fmt.Sprintf("killed on %d of its last %d stops", st.Forced, st.Stops)
	case "clean":
		return "the last stop was clean"
	case "not_measured":
		return "not measured on this server"
	default:
		return "no stop recorded yet"
	}
}

func printAppStops(w io.Writer, st apiclient.AppStops) {
	_, _ = fmt.Fprintf(w, "%s: %s\n", st.App, stopsLine(st))
	if st.Explanation != "" {
		_, _ = fmt.Fprintln(w, st.Explanation)
	}
	if st.ExecLine != "" {
		_, _ = fmt.Fprintf(w, "Use this start command: %s\n", st.ExecLine)
	}
	if st.Fix != nil {
		_, _ = fmt.Fprintf(w, "Fix: change %s from %s to %s, then restart and measure.\n", st.Fix.Field, st.Fix.From, st.Fix.To)
		_, _ = fmt.Fprintln(w, stopsFixImpact)
	}
	if st.Check != nil {
		_, _ = fmt.Fprintf(w, "Last check: %s\n", st.Check.Message)
	}
}

func runAppsStopsFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps stops fix", "print the results as a JSON array to stdout and nothing else", stderr)
	all := fs.Bool("all", false, "fix every app that is killed on its stops, one at a time")
	yes := fs.Bool("yes", false, "do not ask before changing the app")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps stops fix <name>|--all [--dry-run] [--yes]\n\nChanges one runtime option, restarts and measures the stop. The old value comes back if it did not help.\n"+stopsFixImpact+"\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if (*all && fs.NArg() > 0) || (!*all && fs.NArg() != 1) {
		fs.Usage()
		return exitUsage
	}
	dryRun := dryRunRequested
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	names := fs.Args()
	if *all {
		items, err := client.ListStops(ctx)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list stops: %w", err))
		}
		names = nil
		for _, st := range items {
			if st.State == "forced" {
				names = append(names, st.App)
			}
		}
	}

	results := []apiclient.AppStops{}
	var failed error
	for _, name := range names {
		st, err := fixOneAppStops(ctx, client, name, dryRun, *yes, stderr)
		if err != nil {
			failed = fmt.Errorf("fix stops of app %q: %w", name, err)
			_, _ = fmt.Fprintln(stderr, failed)
			var apiErr *apiclient.APIError
			// A bad sign-in fails every app, while rights differ from app to app.
			if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusUnauthorized {
				break
			}
		}
		if st.App != "" {
			results = append(results, st)
		}
	}
	code := writeScheduledTaskResult(stdout, stderr, of, results, func() {
		for _, st := range results {
			printAppStops(stdout, st)
		}
		if len(names) == 0 {
			_, _ = fmt.Fprintln(stdout, "No app is killed on its stops among the ones measured.")
		}
	})
	if failed != nil {
		return exitCodeForError(failed)
	}
	return code
}

func fixOneAppStops(ctx context.Context, client *Client, name string, dryRun, yes bool, stderr io.Writer) (apiclient.AppStops, error) {
	plan, err := client.GetAppStops(ctx, name)
	if err != nil {
		return apiclient.AppStops{}, err
	}
	if dryRun {
		return plan, nil
	}
	if plan.Fix == nil {
		printAppStops(stderr, plan)
		return plan, errors.New("there is nothing to change automatically")
	}
	printAppStops(stderr, plan)
	if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Change %s of %s from %s to %s and replace its container", plan.Fix.Field, name, plan.Fix.From, plan.Fix.To), yes, "--yes"); err != nil {
		return plan, err
	}
	if _, err := client.FixAppStops(ctx, name, plan); err != nil {
		return plan, err
	}
	deadline := time.Now().Add(stopsFixTimeout)
	for {
		now, err := client.GetAppStops(ctx, name)
		if err != nil {
			return plan, err
		}
		if now.Check == nil {
			return now, errors.New("the server no longer knows about this check, see apps stops")
		}
		switch now.Check.Status {
		case "fixed":
			return now, nil
		case "checking":
		default:
			return now, errStopNotFixed
		}
		if time.Now().After(deadline) {
			return now, errors.New("the check is still running, see apps stops")
		}
		time.Sleep(stopsFixPoll)
	}
}
