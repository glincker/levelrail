package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Without --restore-as a Postgres restore overwrites live data, so it is confirmed by typing the database name.
// With --restore-as the source is only read, so no confirmation is asked.
func runPITRRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "pitr restore", "print the started restore attempt as JSON to stdout and nothing else", stderr)
	var baseBackupID, targetTime, confirm, restoreAs string
	fs.StringVar(&baseBackupID, "base-backup", "", "id of a previously succeeded base backup (for MongoDB, a backup) to replay forward from (required)")
	fs.StringVar(&targetTime, "target-time", "", "RFC3339 timestamp to restore to (required; must fall within \"pitr status\"'s reported window)")
	fs.StringVar(&restoreAs, "restore-as", "", "name of a new database to restore into, leaving the source untouched (required for MySQL, MariaDB and MongoDB)")
	fs.StringVar(&confirm, "confirm", "", "must exactly equal the database name to skip the interactive confirmation prompt")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, pitrRestoreUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	name, ok := requireOneArg(fs, stderr, prog, "pitr restore", "database name")
	if !ok {
		return exitUsage
	}

	if baseBackupID == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--base-backup is required"))
	}
	if targetTime == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--target-time is required"))
	}

	var waitTimeout time.Duration
	if *waitP {
		d, err := parseOpTimeout(*timeoutP)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		waitTimeout = d
	}

	if restoreAs == "" {
		if err := resolveRestoreConfirmation(name, confirm, stdin, stderr); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	started, err := client.TriggerPITRRestore(context.Background(), name, baseBackupID, targetTime, restoreAs)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore database %q to %q: %w", name, targetTime, err))
	}

	if *waitP {
		final, code, werr := waitForOperation(context.Background(), waitTimeout, opWaitPollInterval, started,
			func(r apiclient.PITRRestoreHistoryResource) string { return r.Status },
			func(ctx context.Context) (apiclient.PITRRestoreHistoryResource, bool, error) {
				list, err := client.ListPITRRestores(ctx, name)
				if err != nil {
					return started, false, err
				}
				for _, r := range list {
					if r.ID == started.ID {
						return r, true, nil
					}
				}
				return started, false, nil
			})
		if werr != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for restore %q: %w", started.ID, werr))
		}
		if rc := writeScheduledTaskResult(stdout, stderr, of, final, func() {
			_, _ = fmt.Fprintf(stdout, "point-in-time restore %q of database %q to %q: %s\n", final.ID, name, targetTime, waitedStatus(final.Status, code))
		}); rc != exitOK {
			return rc
		}
		return code
	}

	return writeScheduledTaskResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "point-in-time restore %q of database %q to %q started; check \"%s pitr status %s\" for the database's own condition once it finishes\n", started.ID, name, targetTime, prog, name)
	})
}

func pitrRestoreUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s pitr restore <database> --base-backup ID --target-time RFC3339 [--confirm NAME | --restore-as NEW] [flags]

With --restore-as, creates a new database from --base-backup plus the
archived WAL (Postgres), binlog (MySQL, MariaDB) or captured oplog (MongoDB)
up to --target-time. For MongoDB, --base-backup is the id of a backup. The
source is never written to, so no confirmation is asked.

Without it, Postgres overwrites the live database's data in place. That is
destructive and not undoable short of restoring again. MySQL, MariaDB and
MongoDB require --restore-as.

--target-time must fall within the window "%[1]s pitr status <database>"
(MongoDB: "%[1]s pitr oplog status <database>") reports; a timestamp outside it is rejected before anything is touched.

An in-place restore requires typing the database's exact name to confirm: pass it as
--confirm, or leave --confirm off to be prompted for it interactively.
A missing or mismatched confirmation refuses to call the API at all.

Flags:
  --base-backup string     id of a previously succeeded base backup to replay from (required)
  --target-time string     RFC3339 timestamp to restore to (required)
  --restore-as string      new database to restore into; the source is left untouched
  --confirm string        must exactly equal <database> to skip the interactive prompt
  --wait                   block until the restore finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout string         with --wait, give up and exit 6 after this long (default 5m)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the started restore attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
