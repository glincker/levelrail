package main

import (
	"context"
	"fmt"
	"io"
	"strconv"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDatabasesCopies dispatches "databases copies list|add|remove <database>".
func runDatabasesCopies(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: a3339b60dd8b
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, databasesCopiesUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, databasesCopiesUsage(prog))
		return exitOK
	case "list", "add", "remove":
		return runDatabasesCopiesVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown databases copies subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, databasesCopiesUsage(prog))
		return exitUsage
	}
}

func databasesCopiesUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases copies list <database> [flags]                 copies, their zone, state and lag
  %[1]s databases copies add <database> [--zone Z] [--node ID]   add a PostgreSQL read copy in another zone
  %[1]s databases copies remove <database> --node ID [--force]   remove a read copy and its replication slot

--force forgets a copy whose node cannot be reached; its container and data stay on that node.

Apps read from a copy in their own zone through the "read_url", "read_host"
and "read_port" fields, which name the primary when no healthy copy is near.
"url" and "host" always name the primary.
`, prog)
}

func runDatabasesCopiesVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	cmd := "databases copies " + verb
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, cmd, "print the result as JSON to stdout and nothing else", stderr)
	var zone, node *string
	var force *bool
	switch verb {
	case "add":
		zone = fs.String("zone", "", "zone to place the copy in (default: placement picks)")
		node = fs.String("node", "", "node ID to place the copy on (default: placement picks)")
	case "remove":
		node = fs.String("node", "", "node ID of the copy to remove (required)")
		force = fs.Bool("force", false, "forget the copy even if its node cannot be cleaned")
	}
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s %s <database> [flags]\n\nFlags:\n", prog, cmd)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, cmd, "database name")
	if !ok {
		return exitUsage
	}
	if verb == "remove" && *node == "" {
		_, _ = fmt.Fprintf(stderr, "%s: %s needs --node\n", prog, cmd)
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s for database %q: %w", cmd, name, err))
	}
	switch verb {
	case "add":
		res, err := client.AddDatabaseCopy(ctx, name, apiclient.AddDatabaseCopyRequest{Zone: *zone, NodeID: *node})
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "adding a read copy on node %s in zone %s\n", res.Copy.NodeID, res.Copy.Zone)
			for _, w := range res.Warnings {
				_, _ = fmt.Fprintf(stdout, "note: %s\n", w)
			}
		})
	case "remove":
		res, err := client.RemoveDatabaseCopy(ctx, name, *node, *force)
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			_, _ = fmt.Fprintf(stdout, "removing the read copy on node %s\n", res.NodeID)
		})
	default:
		res, err := client.ListDatabaseCopies(ctx, name)
		if err != nil {
			return fail(err)
		}
		return writeScheduledTaskResult(stdout, stderr, of, res, func() {
			printDatabaseCopies(stdout, res)
		})
	}
}

func printDatabaseCopies(w io.Writer, res apiclient.DatabaseCopyList) {
	if len(res.Copies) == 0 {
		_, _ = fmt.Fprintf(w, "database %q has no copies\n", res.Database)
		return
	}
	for _, c := range res.Copies {
		lag := "-"
		if c.LagSeconds != nil {
			lag = strconv.FormatInt(*c.LagSeconds, 10) + "s"
		}
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\tlag=%s\t%s\n", c.NodeID, c.Zone, c.Role, c.State, lag, c.Message)
	}
}
