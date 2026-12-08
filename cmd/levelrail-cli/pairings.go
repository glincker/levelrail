package main

import (
	"context"
	"fmt"
	"io"
	"text/tabwriter"
	"time"
)

func pairingsUsage(prog string) string {
	// ref: 1bf2cd1fdc45
	return fmt.Sprintf(`Usage:
  %[1]s pairings list [flags]               list pending CLI, mobile and node codes
  %[1]s pairings revoke KIND ID [flags]     revoke one pending code (KIND is cli, mobile or node)

Codes are single use and capped by the pairing.max_ttl runtime setting. The
code values are never shown. Needs a root token.
`, prog)
}

func runPairings(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, pairingsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "list":
		return runPairingsList(prog, args[1:], stdout, stderr, lookupEnv)
	case "revoke":
		return runPairingsRevoke(prog, args[1:], stdout, stderr, lookupEnv)
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, pairingsUsage(prog))
		return exitOK
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown pairings subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprint(stderr, pairingsUsage(prog))
		return exitUsage
	}
}

func runPairingsList(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "pairings list", "print pairings as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pairingsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	rows, err := client.ListPairings(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("list pairings: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "no pending pairings")
			return
		}
		tw := tabwriter.NewWriter(stdout, 0, 0, 2, ' ', 0)
		_, _ = fmt.Fprintln(tw, "KIND\tID\tCREATED BY\tCREATED\tEXPIRES")
		for _, p := range rows {
			_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\n", p.Kind, p.ID, p.CreatedBy, p.CreatedAt.Local().Format(time.DateTime), p.ExpiresAt.Local().Format(time.DateTime))
		}
		_ = tw.Flush()
	})
}

func runPairingsRevoke(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "pairings revoke", "print the result as JSON", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pairingsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "pairings revoke", "a kind and an id", 2)
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	if err := client.RevokePairing(context.Background(), rest[0], rest[1]); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("revoke pairing %s %q: %w", rest[0], rest[1], err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, map[string]string{"kind": rest[0], "id": rest[1], "status": "revoked"}, func() {
		_, _ = fmt.Fprintf(stdout, "pairing %s %q revoked\n", rest[0], rest[1])
	})
}
