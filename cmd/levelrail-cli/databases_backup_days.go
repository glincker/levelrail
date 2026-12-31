package main

import (
	"context"
	"fmt"
	"io"
)

func runDatabasesBackupDays(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases backup-days", "print the days as JSON to stdout and nothing else", stderr)
	days := fs.Int("days", 0, "days to show, ending today (0 = 30)")
	timezone := fs.String("timezone", "", "IANA time zone that decides the day (default UTC)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s databases backup-days <name> [--days N] [--timezone ZONE] [flags]\n\nShows backup runs per day, including days with none.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases backup-days", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.GetDatabaseBackupDays(context.Background(), name, *days, *timezone)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get backup days for database %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "%-12s %10s %8s %8s\n", "DATE", "SUCCEEDED", "FAILED", "RUNNING")
		for _, d := range res.Days {
			_, _ = fmt.Fprintf(stdout, "%-12s %10d %8d %8d\n", d.Date, d.Succeeded, d.Failed, d.Running)
		}
	})
}
