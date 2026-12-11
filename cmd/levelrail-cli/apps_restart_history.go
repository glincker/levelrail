package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

func runAppsRestartHistory(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6f849bacd9b4
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps restart-history", "print the history as JSON to stdout and nothing else", stderr)
	limit := fs.Int("limit", 0, "show at most this many restarts (default: all kept)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps restart-history <app-name> [flags]\n\nWhen the app's container restarted, with its exit code and whether it ran out of memory.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps restart-history", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	history, err := client.ListAppRestarts(context.Background(), name, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restart history of app %q: %w", name, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, history, func() {
		if len(history.Restarts) == 0 {
			_, _ = fmt.Fprintf(stdout, "no restarts recorded for %q\n", name)
			return
		}
		for _, r := range history.Restarts {
			cause := "exit code unknown"
			if r.ExitCode != nil {
				cause = fmt.Sprintf("exit %d", *r.ExitCode)
			}
			if r.OOMKilled {
				cause += ", out of memory"
			}
			_, _ = fmt.Fprintf(stdout, "%s  %s  %s\n", r.At.UTC().Format(time.RFC3339), cause, r.Container)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
