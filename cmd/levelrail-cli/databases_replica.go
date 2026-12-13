package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

func databasesReplicaUsage(prog string) string {
	// ref: d41d3364dd74
	return fmt.Sprintf(`Usage:
  %[1]s databases replica status <database>
  %[1]s databases replica run <database>
  %[1]s databases replica promote <database> --node ID --fence holder-stopped|holder-lost [--dry-run] [flags]

Checks that a PostgreSQL read replica can take over as the writer (it is streaming, its lag is within the
databases.promote_max_lag_seconds setting, no other promotion waits) and records the request. --fence states that
the current writer is stopped or lost, so it cannot write. --dry-run only prints the checks.
"run" carries out the waiting request (needs the databases.promote_execute setting on); "status" shows the newest one.
`, prog)
}

// runDatabasesReplica dispatches "databases replica promote".
func runDatabasesReplica(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) > 0 && (args[0] == "status" || args[0] == "run") {
		return runDatabasesReplicaState(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	}
	if len(args) == 0 || args[0] != "promote" {
		_, _ = fmt.Fprint(stderr, databasesReplicaUsage(prog))
		return exitUsage
	}
	cmd := "databases replica promote"
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the result as JSON to stdout and nothing else", stderr)
	node := fs.String("node", "", "node ID of the replica to promote (required)")
	fence := fs.String("fence", "", "holder-stopped or holder-lost (required)")
	dry := fs.Bool("dry-run", false, "run the checks and record nothing")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesReplicaUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args[1:], apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, cmd, "database name")
	if !ok {
		return exitUsage
	}
	if *node == "" || *fence == "" {
		_, _ = fmt.Fprintf(stderr, "%s: %s needs --node and --fence\n", prog, cmd)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	res, err := client.PromoteDatabaseReplica(context.Background(), name, *node, *fence, *dry)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for database %q: %w", cmd, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() { printPromoteResult(stdout, res) })
}

func printPromoteResult(w io.Writer, res apiclient.PromoteReplicaResult) {
	for _, c := range res.Checks {
		mark := "ok  "
		if !c.OK {
			mark = "FAIL"
		}
		_, _ = fmt.Fprintf(w, "%s %s %s\n", mark, c.Name, c.Detail)
	}
	switch {
	case res.PromotionID != "":
		_, _ = fmt.Fprintf(w, "promotion %s requested for node %s\n", res.PromotionID, res.NodeID)
	case res.Ready:
		_, _ = fmt.Fprintln(w, "ready: the replica can be promoted")
	}
}

// runDatabasesReplicaState handles "databases replica status" and "databases replica run".
func runDatabasesReplicaState(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := "databases replica " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesReplicaUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, cmd, "database name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var res apiclient.DatabasePromotionStatus
	var err error
	if verb == "run" {
		res, err = client.RunDatabasePromotion(context.Background(), name)
	} else {
		res, err = client.GetDatabaseReplicaStatus(context.Background(), name)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for database %q: %w", cmd, name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, res, func() {
		_, _ = fmt.Fprintf(stdout, "promotion %s node %s state %s\n", res.ID, res.NodeID, res.State)
		if res.Error != "" {
			_, _ = fmt.Fprintf(stdout, "error: %s\n", res.Error)
		}
	})
}
