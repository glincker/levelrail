package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

func runDatabasesRestoreEstimate(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases restore-estimate", "print the estimate as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s databases restore-estimate <name> [flags]\n\nShows the median time of this database's past successful restores.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases restore-estimate", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.GetDatabaseRestoreEstimate(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get restore estimate for database %q: %w", name, err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if !res.Known || res.MedianSeconds == nil {
			_, _ = fmt.Fprintln(stdout, "unknown: no past successful restore of this database")
			return
		}
		_, _ = fmt.Fprintf(stdout, "median %s from %d past restores\n", time.Duration(*res.MedianSeconds)*time.Second, res.Samples)
	})
}
