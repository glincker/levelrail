package main

import (
	"context"
	"fmt"
	"io"
)

// runDatabasesRestart implements "databases restart <name>": POST /api/v1/databases/{name}/restart.
func runDatabasesRestart(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 57b8c6611d44
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases restart", "print the database as JSON to stdout and nothing else", stderr)
	action := databaseAction{prog: prog, verb: "restart"}
	action.wait, action.timeout = opWaitFlags(fs, "restart")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s databases restart <name> [flags]\n\nRemoves the database's container and lets the reconciler build a new one on\nthe same data volume. Connections drop while it comes back.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "databases restart", "database name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if err := action.checkTimeout(); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	restarted, err := client.RestartDatabase(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restart database %q: %w", name, err))
	}
	return action.finish(client, restarted, jsonOut, of, stdout, stderr)
}
