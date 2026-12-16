package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runSchedules implements "schedules": everything due in the coming days.
func runSchedules(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 829a99a697e7
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "schedules", "print the result as JSON to stdout and nothing else", stderr)
	days := fs.Int("days", 0, "days ahead to show (default: the server's setting)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s schedules [--days N]    backups, jobs, restarts, deploys, pipelines, sleep and maintenance coming up\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.Schedules(context.Background(), *days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("schedules: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		if len(res.Items) == 0 {
			_, _ = fmt.Fprintf(stdout, "nothing scheduled in the next %d days\n", res.Days)
			return
		}
		for _, e := range res.Items {
			_, _ = fmt.Fprintf(stdout, "%s  %-11s  %s  %s\n", e.At, e.Kind, strings.Join(e.Targets, ","), e.Label)
		}
		if res.Truncated {
			_, _ = fmt.Fprintln(stdout, "some schedules have more runs than shown")
		}
	})
}
