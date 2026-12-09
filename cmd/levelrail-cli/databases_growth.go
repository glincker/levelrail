package main

import (
	"context"
	"fmt"
	"io"
	"sort"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDatabasesGrowth(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases growth", "print the history as JSON to stdout and nothing else", stderr)
	days := fs.Int("days", 0, "days of history to read (0 = everything kept)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s databases growth <name> [--days N] [flags]\n\nShows how table and index sizes of a Postgres or MySQL database changed\nover the stored history, largest tables first.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases growth", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	res, err := client.GetDatabaseGrowth(context.Background(), name, *days)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get growth history for database %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "database: %s (%s), last %d days, sampled every %d minutes\n", res.Database, res.Engine, res.Days, res.IntervalMinutes)
		if len(res.Series) == 0 {
			_, _ = fmt.Fprintln(stdout, "no samples yet")
			return
		}
		rows := append(res.Series[:0:0], res.Series...)
		sort.SliceStable(rows, func(i, j int) bool { return lastBytes(rows[i]) > lastBytes(rows[j]) })
		_, _ = fmt.Fprintf(stdout, "%-40s %14s %14s\n", "OBJECT", "FIRST BYTES", "LATEST BYTES")
		for _, s := range rows {
			label := s.Schema + "." + s.Table
			if s.Index != "" {
				label += " / " + s.Index
			}
			_, _ = fmt.Fprintf(stdout, "%-40s %14d %14d\n", label, s.Points[0].Bytes, lastBytes(s))
		}
	})
}

func lastBytes(s apiclient.DatabaseGrowthSeries) int64 {
	if len(s.Points) == 0 {
		return 0
	}
	return s.Points[len(s.Points)-1].Bytes
}
