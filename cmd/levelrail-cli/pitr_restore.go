package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Without --restore-as a Postgres restore overwrites live data, so it is confirmed by typing the database name.
// With --restore-as the source is only read. A backup picked here is shown and confirmed before the start.
func runPITRRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "pitr restore", "print the started restore attempt as JSON to stdout and nothing else", stderr)
	var baseBackupID, targetTime, confirm, restoreAs string
	fs.StringVar(&baseBackupID, "base-backup", "", "id of a succeeded base backup (for MongoDB, a backup) to replay forward from (default: picked for --target-time)")
	fs.StringVar(&targetTime, "target-time", "", "time to restore to: RFC3339, or without --base-backup also a look-back such as 20m (required)")
	var yes bool
	fs.BoolVar(&yes, "yes", false, "with a picked backup and --restore-as, start without asking")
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

	pick := baseBackupID == ""
	if pick && restoreAs == "" && confirm != "" && confirm != name {
		return reportError(stdout, stderr, jsonOut, newValidationError("--confirm %q does not match database name %q, refusing to restore", confirm, name))
	}
	if !pick && restoreAs == "" {
		if err := resolveRestoreConfirmation(name, confirm, stdin, stderr); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if pick {
		plan, err := planPITRRestore(context.Background(), client, prog, name, targetTime, restoreAs, time.Now())
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		if dryRunRequested {
			plan.DryRun = true
			return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
				printPITRPlan(stdout, plan)
				_, _ = fmt.Fprintln(stdout, "dry run, nothing was started")
			})
		}
		printPITRPlan(stderr, plan)
		if restoreAs == "" {
			err = resolveRestoreConfirmation(name, confirm, stdin, stderr)
		} else {
			err = confirmAction(stdin, stderr, fmt.Sprintf("Restore into new database %q", restoreAs), yes, "--yes")
		}
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		// The shown backup and absolute time are sent; the server checks both again.
		baseBackupID, targetTime = plan.BaseBackupID, plan.TargetTime
	}

	started, err := client.TriggerPITRRestore(context.Background(), name, baseBackupID, targetTime, restoreAs)
	if err != nil {
		return reportPITRStartError(prog, name, restoreAs, targetTime, stdout, stderr, jsonOut, err)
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
  %[1]s pitr restore <database> --target-time RFC3339|20m [--base-backup ID] [--confirm NAME | --restore-as NEW] [flags]

Without --base-backup the newest succeeded backup that finished before the
target time is picked and shown with the time in UTC and local time, then
confirmed. If that choice is not certain, the candidates are listed and
nothing starts. --dry-run shows the plan only. A start that gets no answer or
a 5xx is unclear: check "%[1]s pitr restores <database>" before trying again.

With --restore-as, creates a new database from the base backup plus the
archived WAL (Postgres), binlog (MySQL, MariaDB) or captured oplog (MongoDB)
up to --target-time. For MongoDB, --base-backup is the id of a backup. The
source is never written to. With --base-backup no confirmation is asked;
with a picked backup, answer y or pass --yes.

Without it, Postgres overwrites the live database's data in place. That is
destructive and not undoable short of restoring again. MySQL, MariaDB and
MongoDB require --restore-as.

--target-time must fall within the window "%[1]s pitr status <database>"
(MongoDB: "%[1]s pitr oplog status <database>") reports; a timestamp outside it is rejected before anything is touched.

An in-place restore requires typing the database's exact name to confirm: pass it as
--confirm, or leave --confirm off to be prompted for it interactively.
--yes does not replace the typed name.
A missing or mismatched confirmation refuses to call the API at all.

Flags:
  --base-backup string     id of a succeeded base backup to replay from (default: picked)
  --target-time string     RFC3339 time with a zone, or a look-back such as 20m without --base-backup (required)
  --yes                    start a picked restore into --restore-as without asking
  --dry-run                show the picked backup and target, start nothing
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
