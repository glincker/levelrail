package main

import (
	"context"
	"fmt"
	"io"
)

// runBackupTargetsGet implements "backup-targets get <id>": GET
// /api/v1/backup-targets/{id}.
func runBackupTargetsGet(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets get", "print the backup target as JSON to stdout and nothing else", stderr)
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupTargetsGetUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	id, ok := requireOneArg(fs, stderr, prog, "backup-targets get", "backup target id")
	if !ok {
		return exitUsage
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	target, err := client.GetBackupTarget(context.Background(), id)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get backup target %q: %w", id, err))
	}

	if err := renderResult(stdout, of.Format, of.Query, target, func() { printBackupTargetHuman(stdout, target) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printBackupTargetHuman(out io.Writer, t backupTargetResource) {
	_, _ = fmt.Fprintf(out, "id:        %s\n", t.ID)
	_, _ = fmt.Fprintf(out, "name:      %s\n", t.Name)
	_, _ = fmt.Fprintf(out, "provider:  %s\n", t.Provider)
	if t.Endpoint != "" {
		_, _ = fmt.Fprintf(out, "endpoint:  %s\n", t.Endpoint)
	}
	if t.Region != "" {
		_, _ = fmt.Fprintf(out, "region:    %s\n", t.Region)
	}
	_, _ = fmt.Fprintf(out, "bucket:    %s\n", t.Bucket)
	if t.LocalRoot != "" {
		_, _ = fmt.Fprintf(out, "local root: %s\n", t.LocalRoot)
	}
	_, _ = fmt.Fprintf(out, "created:   %s\n", t.CreatedAt)
	_, _ = fmt.Fprintf(out, "encrypt dumps: %t\n", t.EncryptDumps)
	_, _ = fmt.Fprintf(out, "incremental volumes: %t\n", t.IncrementalVolumes)
}

func backupTargetsGetUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets get <id> [flags]

Shows one backup target. Credentials are never included.

Flags:
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the backup target as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
