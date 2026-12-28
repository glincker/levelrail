package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func runDatabasesLinkLogin(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: eb062dd53846
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases link-login", "print the result as JSON", stderr)
	app := fs.String("app", "", "the linked app (required)")
	preset := fs.String("preset", "", "read_write (default) or read_only")
	yes := fs.Bool("yes", false, "switch the app (without it, only a preview)")
	undo := fs.Bool("undo", false, "point the app back at the database owner")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	db, ok := requireOneArg(fs, stderr, prog, "databases link-login", "database name")
	if !ok {
		return exitUsage
	}
	if *app == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--app is required"))
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	var res apiclient.DatabaseLinkLogin
	var err error
	switch {
	case *undo:
		res, err = client.UndoDatabaseLinkLogin(ctx, db, *app)
	case *yes:
		res, err = client.SetDatabaseLinkLogin(ctx, db, *app, *preset)
	default:
		res, err = client.PlanDatabaseLinkLogin(ctx, db, *app, *preset)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("database login of %q on %q: %w", *app, db, err))
	}
	code := render(stdout, stderr, of, res, func() {
		vars := strings.Join(res.EnvVars, ", ")
		switch {
		case !res.Supported:
			_, _ = fmt.Fprintf(stdout, "not available: %s\n", res.Reason)
		case *undo:
			_, _ = fmt.Fprintf(stdout, "%s uses the database owner again (%s)\n", res.App, vars)
		case res.Current == res.Role:
			_, _ = fmt.Fprintf(stdout, "%s uses its own login %s (%s)\n", res.App, res.Role, vars)
		default:
			_, _ = fmt.Fprintf(stdout, "would create %s (%s) and switch %s, then redeploy %s\n", res.Role, res.Preset, vars, res.App)
			_, _ = fmt.Fprintln(stdout, "this login cannot change the schema, so keep migrations on the owner. Apply with --yes")
		}
	})
	if code == exitOK && !res.Supported && *yes {
		return exitUsage
	}
	return code
}
