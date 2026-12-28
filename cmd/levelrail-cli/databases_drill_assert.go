package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesDrillAssert shows, sets (--query) or removes (--clear) the drill assertion.
func runDatabasesDrillAssert(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 5b42c405ca82
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases drill-assert", "print the result as JSON", stderr)
	sql := fs.String("sql", "", "one SELECT returning a single value, run against the restored copy")
	op := fs.String("op", "true", "true, equals or at_least")
	expected := fs.String("expected", "", "value for equals or at_least")
	clearAll := fs.Bool("clear", false, "remove the assertion")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	db, ok := requireOneArg(fs, stderr, prog, "databases drill-assert", "database name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var a apiclient.DrillAssertion
	var err error
	switch {
	case *clearAll:
		a, err = client.SetDrillAssertion(ctx, db, apiclient.DrillAssertion{})
	case *sql != "":
		a, err = client.SetDrillAssertion(ctx, db, apiclient.DrillAssertion{Query: *sql, Op: *op, Expected: *expected})
	default:
		a, err = client.GetDrillAssertion(ctx, db)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("drill assertion of %q: %w", db, err))
	}
	return render(stdout, stderr, of, a, func() {
		if a.Query == "" {
			_, _ = fmt.Fprintln(stdout, "no drill assertion")
			return
		}
		_, _ = fmt.Fprintf(stdout, "%s\nmust be: %s %s\n", a.Query, a.Op, a.Expected)
	})
}
