package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

var deployQueryReasons = map[string]string{
	"no_access":              "you may not read statements of this database",
	"no_baseline":            "no counters were recorded when this deploy started",
	"statements_unavailable": "pg_stat_statements is not enabled, see the database's performance advisor",
	"stats_reset":            "the database's counters were reset since the deploy",
	"database_unreachable":   "the database could not be read",
}

func runAppsDeploysQueries(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: fc5b7f281d5b
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys queries", "print the comparison as JSON to stdout and nothing else", stderr)
	var failOnRegression bool
	fs.BoolVar(&failOnRegression, "fail-on-regression", false, "exit 1 when a statement got new or slower")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps deploys queries <name> [deploy-id] [--json] [--fail-on-regression]\n\nDatabase statements that got new or slower since a deploy (the latest by default).\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) < 1 || len(rest) > 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps deploys queries requires an app name and an optional deploy id\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name, deployID := rest[0], "latest"
	if len(rest) == 2 {
		deployID = rest[1]
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	got, err := client.GetDeployQueries(context.Background(), name, deployID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("compare queries of deploy %q for app %q: %w", deployID, name, err))
	}
	code := writeResult(stdout, stderr, of, got, func() { printDeployQueries(stdout, got) })
	if code == exitOK && failOnRegression {
		for _, d := range got.Databases {
			if len(d.Statements) > 0 {
				return exitCheckFailed
			}
		}
	}
	return code
}

func printDeployQueries(w io.Writer, q apiclient.DeployQueries) {
	if len(q.Databases) == 0 {
		_, _ = fmt.Fprintf(w, "%s uses no managed PostgreSQL database you can see.\n", q.App)
		return
	}
	for _, d := range q.Databases {
		switch {
		case d.Status != "ok":
			reason := deployQueryReasons[d.ReasonCode]
			if reason == "" {
				reason = d.ReasonCode
			}
			_, _ = fmt.Fprintf(w, "%s: unknown, %s\n", d.Database, reason)
		case len(d.Statements) == 0:
			_, _ = fmt.Fprintf(w, "%s: nothing got new or slower (%d statements with at least %d calls)\n", d.Database, d.Compared, q.MinCalls)
		default:
			_, _ = fmt.Fprintf(w, "%s: %d statements got new or slower\n", d.Database, len(d.Statements))
			for _, s := range d.Statements {
				was := ""
				if s.BeforeMeanMs != nil {
					was = fmt.Sprintf(", was %.1f ms", *s.BeforeMeanMs)
				}
				_, _ = fmt.Fprintf(w, "  %-6s %.1f ms%s, %d calls: %s\n", s.Change, s.MeanMs, was, s.Calls, s.Query)
			}
		}
	}
}
