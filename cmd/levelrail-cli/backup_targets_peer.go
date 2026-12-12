package main

import (
	"context"
	"fmt"
	"io"
	"time"
)

func runBackupTargetsPeer(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: ba8ea96d130b
	usage := fmt.Sprintf("Usage:\n  %s backup-targets peer code|add|list|revoke [flags]\n", prog)
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, usage)
		return exitUsage
	}
	sub := args[0]
	switch sub {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, usage)
		return exitOK
	case "code", "add", "list", "revoke":
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown backup-targets peer subcommand %q\n\n%s", prog, sub, usage)
		return exitUsage
	}
	rest, id := args[1:], ""
	if sub == "revoke" && len(rest) > 0 && rest[0] != "" && rest[0][0] != '-' {
		id, rest = rest[0], rest[1:]
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets peer "+sub, "print the result as JSON to stdout and nothing else", stderr)
	var publicURL, name, code string
	var deleteFiles bool
	switch sub {
	case "code":
		fs.StringVar(&publicURL, "url", "", "https address the other server uses to reach this one (default: the configured dashboard URL)")
	case "revoke":
		fs.BoolVar(&deleteFiles, "delete-files", false, "also delete the backups that server stored here")
	case "add":
		fs.StringVar(&name, "name", "", "name of the new backup target (required)")
		fs.StringVar(&code, "code", "", "pairing code from the receiving server (required)")
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, rest, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if sub == "add" && (name == "" || code == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--name and --code are required"))
	}
	if sub == "revoke" && id == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("peer revoke needs the peer id"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	var result any
	var human func()
	var err error
	switch sub {
	case "code":
		out, e := client.CreatePeerBackupCode(ctx, publicURL)
		result, err = out, e
		human = func() {
			_, _ = fmt.Fprintf(stdout, "%s\nSingle use, expires %s.\n", out.Code, out.ExpiresAt.Format(time.RFC3339))
		}
	case "add":
		out, e := client.PairPeerBackupTarget(ctx, name, code)
		result, err = out, e
		human = func() { _, _ = fmt.Fprintf(stdout, "added backup target %s (%s)\n", out.Name, out.ID) }
	case "list":
		out, e := client.ListPeerBackupClients(ctx)
		result, err = out, e
		human = func() {
			for _, p := range out {
				_, _ = fmt.Fprintf(stdout, "%s\t%s\t%s\n", p.ID, p.Name, p.CreatedAt)
			}
		}
	case "revoke":
		err = client.RevokePeerBackupClient(ctx, id, deleteFiles)
		result = map[string]string{"revoked": id}
		human = func() { _, _ = fmt.Fprintf(stdout, "revoked %s\n", id) }
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("backup-targets peer %s: %w", sub, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, result, human); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
