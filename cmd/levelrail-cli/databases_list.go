package main

import (
	"context"
	"fmt"
	"io"
)

// runDatabasesList implements "databases list": GET /api/v1/databases.
func runDatabasesList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases list", "print databases as a JSON array to stdout and nothing else", stderr)
	environmentFlag := fs.String("environment", "", "only databases in this environment (name or id)")
	var tags repeatedFlag
	fs.Var(&tags, "tag", "only databases carrying this tag (one tag)")
	lo := registerListOpts(fs)
	q := fs.String("q", "", "only databases whose name contains this text")
	engine := fs.String("engine", "", "only databases whose engine contains this text")
	wo := registerWatch(fs, lookupEnv)
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s databases list [flags]\n\nLists every managed database the caller's token can read.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	// The databases API filters by a single tag, so a repeat would be silently ignored.
	if len(tags) > 1 {
		return reportError(stdout, stderr, jsonOut, newValidationError("databases list: --tag can be given only once"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	return wo.run(stdout, jsonOut, func() int {

		tag := ""
		if len(tags) == 1 {
			tag = tags[0]
		}
		dbs, err := client.ListDatabasesFiltered(context.Background(), *environmentFlag, tag)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list databases: %w", err))
		}
		dbs = filterItems(dbs, *q != "" || *engine != "", func(d databaseResource) bool {
			return matchesText(*q, d.Name) && matchesText(*engine, d.Engine)
		})
		dbs = applyListOpts(dbs, lo)

		return writeResult(stdout, stderr, of, dbs, func() { printDatabasesTable(stdout, dbs) })
	})
}
