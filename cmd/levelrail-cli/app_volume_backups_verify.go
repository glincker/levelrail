package main

import (
	"context"
	"fmt"
	"io"
)

// Verify only checks the backup; it never performs a live restore.
func runAppVolumeBackupsVerify(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "app-volume-backups verify", "print the started verification attempt as JSON to stdout and nothing else", stderr)
	var backupID string
	fs.StringVar(&backupID, "backup", "", "id of a previously succeeded backup to verify (required)")
	waitP, timeoutP := opWaitFlags(fs, "verification")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appVolumeBackupsVerifyUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest, ok := requireArgs(fs, stderr, prog, "app-volume-backups verify", "an app name and a volume name", 2)
	if !ok {
		return exitUsage
	}
	name, volume := rest[0], rest[1]

	if backupID == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup is required"))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	waitTimeout, terr := opWaitLimit(waitP, timeoutP)
	if terr != nil {
		return reportError(stdout, stderr, jsonOut, terr)
	}

	started, err := client.VerifyVolumeBackup(context.Background(), name, volume, backupID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("verify backup %q for %s/%s: %w", backupID, name, volume, err))
	}

	if *waitP {
		return finishVerificationWait(stdout, stderr, jsonOut, of, waitTimeout, started, prog+" app-volume-backups verifications "+name+" "+volume+" --backup "+backupID,
			func(ctx context.Context) ([]backupVerificationResource, error) {
				return client.ListVolumeBackupVerifications(ctx, name, volume, backupID)
			})
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "verification %q of backup %q started; check \"%s app-volume-backups verifications %s %s --backup %s\" for status\n", started.ID, backupID, prog, name, volume, backupID)
	})
}

func appVolumeBackupsVerifyUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s app-volume-backups verify <app> <volume> --backup ID [flags]

Re-downloads a previously succeeded backup and confirms it is still
intact (checksum, size, and a non-empty check), without ever attempting a
live restore. Returns as soon as the attempt is recorded and under way.
Check "%[1]s app-volume-backups verifications <app> <volume> --backup ID"
to see whether it passed.

Flags:
  --backup string          id of a previously succeeded backup to verify (required)
  --wait                   block until the check finishes; exit 0 passed, 5 failed, 6 timed out
  --timeout string         with --wait, give up and exit 6 after this long (default 5m)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the started verification attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
