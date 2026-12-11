package main

import (
	"context"
	"fmt"
	"io"
)

func runBackupTargetsIncremental(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 762613115042
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets incremental", "print the updated backup target as JSON to stdout and nothing else", stderr)
	var off bool
	fs.BoolVar(&off, "off", false, "turn incremental volume backups off")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupTargetsIncrementalUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	id, ok := requireOneArg(fs, stderr, prog, "backup-targets incremental", "backup target id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	target, err := client.SetBackupTargetIncrementalVolumes(context.Background(), id, !off)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("set incremental backups of %q: %w", id, err))
	}
	if err := renderResult(stdout, of.Format, of.Query, target, func() {
		_, _ = fmt.Fprintf(stdout, "backup target %q incremental volume backups: %t\n", target.Name, target.IncrementalVolumes)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func backupTargetsIncrementalUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets incremental <id> [--off] [flags]

Turns encrypted, deduplicated (restic) volume backups on for a backup target,
or off with --off. Existing backups are not rewritten.

Flags:
  --off                    turn incremental volume backups off
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string         control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string         named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                   print the backup target as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
