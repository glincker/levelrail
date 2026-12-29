package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// attachFollowUp restarts app when asked and returns the line telling the user whether the change is live.
func attachFollowUp(ctx context.Context, client *Client, prog, app string, apply bool, errOut io.Writer) (applied bool, code int, note func(io.Writer)) {
	msg, code := "", exitOK
	if apply {
		msg, applied, code = restartAfterWrite(ctx, client, prog, app, "", errOut)
	}
	return applied, code, func(out io.Writer) {
		switch {
		case msg != "":
			_, _ = fmt.Fprintln(out, msg)
		case !apply:
			_, _ = fmt.Fprintf(out, "pending: %s picks it up on its next restart; apply now with %s (or pass --apply)\n", app, applyCommand(ctx, client, prog, app))
		}
	}
}

// No get subcommand: the attached database already shows on 'apps get'.
func runAppsDatabase(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsDatabaseUsage(prog))
		return exitUsage
	}

	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsDatabaseUsage(prog))
		return exitOK
	case "set":
		return runAppsDatabaseSet(prog, args[1:], stdout, stderr, lookupEnv)
	case "clear":
		return runAppsDatabaseClear(prog, args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown apps database subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, appsDatabaseUsage(prog))
		return exitUsage
	}
}

func appsDatabaseUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps database set <name> --database-name NAME [--env-var VAR] [--field FIELD]   attach a managed database
  %[1]s apps database clear <name> [flags]                                                detach an app's database

"%[1]s apps connect <app> <database>" is the canonical way to attach a
database and takes several; this single-database form keeps working.

Attaching a database injects a connection env var (default DATABASE_URL,
field "url") into the app's container at container-create time. See
"%[1]s databases list" for existing databases.

Run "%[1]s apps database <subcommand> -h" for a subcommand's own flags.
`, prog)
}

func runAppsDatabaseSet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps database set", "print the resulting attachment as JSON to stdout and nothing else", stderr)
	var databaseName, envVar, field string
	var apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so it gets the connection")
	fs.StringVar(&databaseName, "database-name", "", "an already-created database's name (required)")
	fs.StringVar(&envVar, "env-var", "", "env var name to inject (default DATABASE_URL)")
	fs.StringVar(&field, "field", "", "database field to resolve (default \"url\", engine-dependent otherwise)")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps database set <name> --database-name NAME [--apply] [flags]\n\nAttaches an already-created managed database to <name> as its\nconnection-env-var source. An omitted --env-var or --field keeps the\ncurrent attachment's value.\n\nFlags:\n", prog))

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "apps database set", "app name")
	if !ok {
		return exitUsage
	}
	if databaseName == "" {
		_, _ = fmt.Fprintf(stderr, "%s: apps database set requires --database-name\n\n", prog)
		fs.Usage()
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	// The PUT defaults blank values, so resend what the app already has.
	if envVar == "" || field == "" {
		app, err := client.GetApp(context.Background(), name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read app %q: %w", name, err))
		}
		if cur := app.DatabaseAttachment; cur != nil {
			if envVar == "" {
				envVar = cur.EnvVar
			}
			if field == "" {
				field = cur.Field
			}
		}
	}

	result, err := client.SetAppDatabaseAttachment(context.Background(), name, setAppDatabaseRequest{
		DatabaseName: databaseName,
		EnvVar:       envVar,
		Field:        field,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set database for app %q: %w", name, err))
	}

	out := struct {
		apiclient.AppDatabaseResource
		Applied bool `json:"applied"`
	}{AppDatabaseResource: result}
	applied, code, note := attachFollowUp(context.Background(), client, prog, name, apply, stderr)
	out.Applied = applied
	if rc := writeResult(stdout, stderr, of, out, func() {
		printAppDatabaseHuman(stdout, result)
		note(stdout)
	}); rc != exitOK {
		return rc
	}
	return code
}

func runAppsDatabaseClear(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps database clear", "print {\"cleared\": true} as JSON to stdout on success and nothing else", stderr)
	var apply bool
	fs.BoolVar(&apply, "apply", false, "restart the app now so it drops the connection")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps database clear <name> [--apply] [flags]\n\nDetaches whatever database <name> currently resolves its connection\nenv var from.\n\nFlags:\n", prog))

	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps database clear", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}

	if err := client.ClearAppDatabaseAttachment(context.Background(), name); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("clear database for app %q: %w", name, err))
	}

	applied, code, note := attachFollowUp(context.Background(), client, prog, name, apply, stderr)
	if rc := writeResult(stdout, stderr, of, map[string]bool{"cleared": true, "applied": applied}, func() {
		_, _ = fmt.Fprintf(stdout, "database detached for app %q\n", name)
		note(stdout)
	}); rc != exitOK {
		return rc
	}
	return code
}

func printAppDatabaseHuman(out io.Writer, r appDatabaseResource) {
	_, _ = fmt.Fprintf(out, "app_name:      %s\n", r.AppName)
	_, _ = fmt.Fprintf(out, "database_name: %s\n", r.DatabaseName)
	_, _ = fmt.Fprintf(out, "env_var:       %s\n", r.EnvVar)
	_, _ = fmt.Fprintf(out, "field:         %s\n", r.Field)
}
