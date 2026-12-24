package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesDiff compares two databases. It only prints: the SQL is never sent to a server.
func runDatabasesDiff(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var sqlOnly, exitCode bool
	c, code, ok := parseDBAccess(prog, "databases diff", "databases diff <database> <other> [--sql] [--exit-code] [flags]", args, 2, "a database and the database to compare it with", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&sqlOnly, "sql", false, "print only the SQL that makes <database> match <other> (review before running)")
		fs.BoolVar(&exitCode, "exit-code", false, fmt.Sprintf("exit %d when the schemas differ or could not be read in full, for CI", exitSchemaDiffers))
	})
	if !ok {
		return code
	}
	diff, err := c.client.CompareDatabaseSchemas(context.Background(), c.rest[0], c.rest[1])
	if err != nil {
		return c.fail(fmt.Errorf("databases diff: %w", err))
	}
	view := apiclient.DatabaseBranchSchemaDiff{Branch: diff.With, Against: diff.Database, Summary: diff.Summary, Changes: diff.Changes, SQL: diff.SQL, Truncated: diff.Truncated}
	if code := c.result(diff, func() { printSchemaDiff(stdout, view, sqlOnly) }); code != exitOK {
		return code
	}
	if sqlOnly && diff.Truncated {
		_, _ = fmt.Fprintln(stderr, "warning: the object cap cut the read short, so this SQL is incomplete; raise databases.schema_diff_max_objects")
	}
	if exitCode && (len(diff.Changes) > 0 || diff.Truncated) {
		return exitSchemaDiffers
	}
	return exitOK
}
