package main

import (
	"context"
	"fmt"
	"io"
)

// runSystemMirrors probes the configured fallback mirrors read-only.
func runSystemMirrors(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 108c366f470c
	// ref: 9a41f6c0d3e8
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "system mirrors", "print the mirror results as JSON", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s system mirrors\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rows, err := client.GetSystemMirrors(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("system mirrors: %w", err))
	}
	return finishRender(stdout, stderr, of, rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "no fallback mirror is configured")
		}
		for _, m := range rows {
			state := "ok " + m.Tag
			if !m.OK {
				state = "DOWN " + m.Error
			} else if m.Behind {
				state += " (behind)"
			}
			served := m.LastServedAt
			if served == "" {
				served = "never"
			}
			_, _ = fmt.Fprintf(stdout, "%-48s %5dms  %-7s fails=%d last=%s  %s\n", m.Entry, m.LatencyMS, m.FailoverState, m.ConsecutiveFailures, served, state)
		}
	})
}
