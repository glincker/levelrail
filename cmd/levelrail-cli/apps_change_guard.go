package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runAppsChangeGuard(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 48a4efcdd894
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps change-guard", "print the result as JSON to stdout and nothing else", stderr)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps change-guard <app-name> [flags]\n\nSays whether the last config change broke the app. Nothing is reverted.\n\nFlags:\n", prog))
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	appName, ok := requireOneArg(fs, stderr, prog, "apps change-guard", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	g, err := client.GetChangeGuard(context.Background(), appName)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("change guard for app %q: %w", appName, err))
	}
	return writeResult(stdout, stderr, of, g, func() {
		printChangeGuard(stdout, g, time.Now())
	})
}

func printChangeGuard(out io.Writer, g apiclient.ChangeGuard, now time.Time) {
	_, _ = fmt.Fprintf(out, "verdict: %s\n", strings.ReplaceAll(g.Verdict, "_", " "))
	_, _ = fmt.Fprintf(out, "why:     %s\n", g.Message)
	if g.Revision == 0 {
		return
	}
	fields := make([]string, len(g.Changes))
	for i, c := range g.Changes {
		fields[i] = c.Kind + " " + c.Field
	}
	_, _ = fmt.Fprintf(out, "change:  revision %d (%s)\n", g.Revision, strings.Join(fields, ", "))
	if g.AppliedAt != nil {
		_, _ = fmt.Fprintf(out, "applied: %s\n", humanAgo(*g.AppliedAt, now))
	}
	if !g.Final {
		_, _ = fmt.Fprintln(out, "not final: run again once the watch window has passed")
	}
}
