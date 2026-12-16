package main

import (
	"context"
	"fmt"
	"io"
	"strings"
)

// runNodesFailureTimeline implements "nodes failure-timeline <id> [--limit N] [--json]".
func runNodesFailureTimeline(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6452b6bd13ba
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "nodes failure-timeline", "print the timeline as JSON", stderr)
	limit := fs.Int("limit", 0, "most recent steps to show (0 uses the server default)")
	fs.Usage = func() {
		_, _ = fmt.Fprint(stderr, nodesSimpleUsage(prog, "failure-timeline <id> [--limit N]", "Shows what happened to a failing node over time, newest first: phase changes and each move, fence, wait or failure."))
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "nodes failure-timeline", "node id")
	if !ok {
		return exitUsage
	}
	if *limit < 0 {
		_, _ = fmt.Fprintln(stderr, "--limit must not be negative")
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	tl, err := client.GetNodeFailureTimeline(context.Background(), id, *limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("failure timeline of node %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, tl, func() {
		if len(tl.Events) == 0 {
			_, _ = fmt.Fprintf(stdout, "node %s: no failure events recorded\n", tl.NodeID)
			return
		}
		for _, e := range tl.Events {
			what := e.Phase
			if what == "" {
				what = fmt.Sprintf("%s %s %s", e.Action, e.Kind, e.Name)
			}
			line := fmt.Sprintf("%s  %s", e.At, what)
			if e.Target != "" {
				line += " -> " + e.Target
			}
			if e.Reason != "" {
				line += " (" + strings.TrimSpace(e.Reason) + ")"
			}
			_, _ = fmt.Fprintln(stdout, line)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
