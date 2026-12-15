package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesExtensions dispatches "databases extensions list|enable|disable <database> [ext]".
func runDatabasesExtensions(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 72191d133cb4
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesExtensionsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesExtensionsUsage(prog))
		return exitOK
	case "list", "enable", "disable":
		return runDatabasesExtensionsVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases extensions subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, databasesExtensionsUsage(prog))
		return exitUsage
	}
}

func databasesExtensionsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases extensions list <database>                         available and installed PostgreSQL extensions
  %[1]s databases extensions enable <database> <extension>           install an extension (for example vector, postgis)
  %[1]s databases extensions disable <database> <extension> --yes    drop an extension; --cascade also drops dependent objects

Disable refuses when other objects depend on the extension and prints why.
`, prog)
}

func runDatabasesExtensionsVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := "databases extensions " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the result as JSON to stdout and nothing else", stderr)
	var yes, cascade *bool
	if verb == "disable" {
		yes = fs.Bool("yes", false, "confirm dropping the extension")
		cascade = fs.Bool("cascade", false, "also drop objects that depend on the extension")
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	want := 2
	if verb == "list" {
		want = 1
	}
	if len(rest) != want {
		_, _ = fmt.Fprintf(stderr, "%s: %s: expected %d argument(s), see \"%s databases extensions help\"\n", prog, cmd, want, prog)
		return exitUsage
	}
	if verb == "disable" && !*yes {
		_, _ = fmt.Fprintf(stderr, "%s: %s: dropping %q is destructive, pass --yes to confirm\n", prog, cmd, rest[1])
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	name := rest[0]
	switch verb {
	case "list":
		res, err := client.ListDatabaseExtensions(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for database %q: %w", cmd, name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() { printDatabaseExtensions(stdout, res) })
	case "enable":
		res, err := client.EnableDatabaseExtension(ctx, name, rest[1])
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for database %q: %w", cmd, name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "extension %s enabled on %s (version %s)\n", res.Name, name, res.InstalledVersion)
		})
	default:
		res, err := client.DisableDatabaseExtension(ctx, name, rest[1], *cascade)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for database %q: %w", cmd, name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "extension %s disabled on %s\n", res.Name, name)
		})
	}
}

func printDatabaseExtensions(w io.Writer, res apiclient.DatabaseExtensions) {
	tw := tabwriter.NewWriter(w, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tDEFAULT\tINSTALLED\tCOMMENT")
	for _, e := range res.Extensions {
		inst := "-"
		if e.Installed {
			inst = e.InstalledVersion
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\n", e.Name, e.DefaultVersion, inst, e.Comment)
	}
	_ = tw.Flush()
}
