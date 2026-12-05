package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"time"
)

func runDatabasesHealth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 867e52bd14f3
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases health", "print the figures as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s databases health <name> [flags]\n\nShows the latest sampled Postgres figures: connections, cache hit ratio\nand long running query count. A figure that was not measured prints as\nunknown. No query text is collected.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases health", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.GetDatabaseHealthFigures(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get health figures for database %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		num := func(v *float64, format string) string {
			if v == nil {
				return "unknown"
			}
			return fmt.Sprintf(format, *v)
		}
		sampled := "never"
		if res.SampledAt != nil {
			sampled = res.SampledAt.UTC().Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(stdout, "database:             %s (%s)\nfigures:              %s, sampled %s\n", res.Database, res.Engine, res.Availability, sampled)
		_, _ = fmt.Fprintf(stdout, "connections:          %s of %s (%s)\n", num(res.ConnectionsUsed, "%.0f"), num(res.ConnectionsMax, "%.0f"), num(res.ConnectionsPercent, "%.0f%%"))
		_, _ = fmt.Fprintf(stdout, "cache hit ratio:      %s\n", num(res.CacheHitPercent, "%.1f%%"))
		_, _ = fmt.Fprintf(stdout, "long running queries: %s (running over %ss)\n", num(res.LongRunningQueries, "%.0f"), strconv.Itoa(res.LongQuerySeconds))
	})
}
