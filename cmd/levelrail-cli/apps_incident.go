package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

// runAppsIncident implements "apps incident <name>": one sorted timeline for a time window.
func runAppsIncident(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 1089f4c29b30
	label := "apps incident"
	fs, tokenP, apiP, profileP, jsonP, outP, queryP := apiFlagSet(prog, label, "print the result as JSON to stdout and nothing else", stderr)
	from := fs.String("from", "6h", "window start: a duration such as 6h or 2d, or an RFC3339 time")
	to := fs.String("to", "", "window end as an RFC3339 time (default: now)")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiP, profileP, jsonP, outP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, label, "1 argument", 1)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.GetAppIncidentTimeline(context.Background(), pos[0], *from, *to)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s %q: %w", label, pos[0], err))
	}
	return writeResult(stdout, stderr, of, res, func() {
		if len(res.Entries) == 0 {
			_, _ = fmt.Fprintf(stdout, "nothing recorded for %q in this window\n", pos[0])
			return
		}
		if c := res.ProbableCause; c != nil {
			_, _ = fmt.Fprintf(stdout, "probable cause (first failure): %s %s\n\n", c.Source, c.Title)
		}
		for _, e := range res.Entries {
			_, _ = fmt.Fprintf(stdout, "%s  %-6s %s  %s\n", e.At.Format(time.RFC3339), e.Source, e.Title, e.Detail)
		}
		if res.ProbableCause != nil {
			_, _ = fmt.Fprintf(stdout, "\nnext: %s apps diagnose %s --fix\n", prog, pos[0])
		}
	})
}
