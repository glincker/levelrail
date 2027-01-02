package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Refuses before any network call unless the confirmation matches databaseName exactly.
// EOF on stdin counts as refusal, so a script without --confirm is never silently allowed.
func resolveRestoreConfirmation(databaseName, confirmFlag string, stdin io.Reader, stderr io.Writer) error {
	if confirmFlag != "" {
		if confirmFlag != databaseName {
			return newValidationError("--confirm %q does not match database name %q, refusing to restore", confirmFlag, databaseName)
		}
		return nil
	}

	_, _ = fmt.Fprintf(stderr, "This overwrites database %q's live data in place. This cannot be undone short of restoring again from a different backup.\n", databaseName)
	_, _ = fmt.Fprintf(stderr, "Type %q to confirm: ", databaseName)
	line, err := readTyped(stdin)
	if err != nil && line == "" {
		// EOF on stdin is refused, not hung on or guessed, and reported as a validation error.
		return newValidationError("read confirmation: %v", err)
	}
	typed := strings.TrimSpace(line)
	if typed != databaseName {
		return newValidationError("confirmation %q does not match database name %q, refusing to restore", typed, databaseName)
	}
	return nil
}

// Overwrites live data in place, so it needs the root tier and the exact confirmation above.
func runBackupsRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backups restore", "print the started restore attempt as JSON to stdout and nothing else", stderr)
	var backupID, confirm string
	var latest, safety, pauseApps bool
	var databases stringList
	fs.Var(&databases, "database", "restore only this database of the backup (repeatable; default all)")
	fs.BoolVar(&pauseApps, "pause-apps", false, "stop the apps that use this database while restoring, then start them again")
	fs.BoolVar(&safety, "safety-backup", false, "back up the current data first, and restore nothing if that fails")
	fs.StringVar(&backupID, "backup", "", "id of a previously succeeded backup to restore from (required unless --latest or picked on a terminal)")
	fs.BoolVar(&latest, "latest", false, "restore from the newest succeeded backup instead of naming one")
	fs.StringVar(&confirm, "confirm", "", "must exactly equal the database name to skip the interactive confirmation prompt")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupsRestoreUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest := fillName(fs, stderr, prog, "backups restore", "a database name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: backups restore requires exactly one database name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]

	if backupID != "" && latest {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup and --latest are mutually exclusive"))
	}
	pick := backupID == "" && !latest
	if pick && (ciMode || wantsMachineOutput(fs) || jsonOut || !restorePickIsTTY(stdin)) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup is required (or --latest)"))
	}

	var waitTimeout time.Duration
	if *waitP {
		d, err := parseOpTimeout(*timeoutP)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		waitTimeout = d
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	// A wrong --confirm is refused below before anything is listed.
	if pick && (confirm == "" || confirm == name) {
		// One buffered reader, so the pick does not swallow the typed confirmation.
		stdin = bufio.NewReader(stdin)
		id, err := pickRestoreBackup(context.Background(), client, prog, name, stdin, stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		backupID = id
	}

	if err := resolveRestoreConfirmation(name, confirm, stdin, stderr); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	if latest {
		history, err := client.ListBackups(context.Background(), name, apiclient.ListBackupsOptions{Limit: 50})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backups for database %q: %w", name, err))
		}
		id, ok := newestSucceededBackup(history)
		if !ok {
			return reportError(stdout, stderr, jsonOut, newValidationError("database %q has no succeeded backup to restore from; see \"%s backups list %s\"", name, prog, name))
		}
		backupID = id
	}

	trigger := client.TriggerRestore
	if safety {
		trigger = client.TriggerRestoreWithSafetyBackup
	}
	if len(databases) > 0 {
		trigger = func(ctx context.Context, name, backupID string) (apiclient.RestoreHistoryResource, error) {
			return client.TriggerRestoreDatabases(ctx, name, backupID, safety, databases)
		}
	}
	if pauseApps {
		trigger = func(ctx context.Context, name, backupID string) (apiclient.RestoreHistoryResource, error) {
			return client.TriggerRestoreWith(ctx, name, apiclient.TriggerRestoreRequest{BackupID: backupID, SafetyBackup: safety, Databases: databases, PauseApps: true})
		}
	}
	started, err := trigger(context.Background(), name, backupID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore database %q: %w", name, err))
	}

	if len(started.PausedApps) > 0 {
		_, _ = fmt.Fprintf(stderr, "apps paused while restoring, started again when it ends: %s\n", strings.Join(started.PausedApps, ", "))
	}

	if *waitP {
		final, code, werr := waitForOperation(context.Background(), waitTimeout, opWaitPollInterval, started,
			func(r apiclient.RestoreHistoryResource) string { return r.Status },
			func(ctx context.Context) (apiclient.RestoreHistoryResource, bool, error) {
				list, err := client.ListRestores(ctx, name)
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
		if err := renderResult(stdout, of.Format, of.Query, final, func() {
			_, _ = fmt.Fprintf(stdout, "restore %q of database %q from backup %q: %s\n", final.ID, name, backupID, waitedStatus(final.Status, code))
			printWaitError(stdout, final.Error)
			retry := fmt.Sprintf("%s backups restore %s --backup %s", prog, name, backupID)
			for _, d := range databases {
				retry += " --database " + quoteArgv([]string{d})
			}
			if safety {
				retry += " --safety-backup"
			}
			if pauseApps {
				retry += " --pause-apps"
			}
			printWaitNext(stdout, code, waitNext{history: fmt.Sprintf("%s backups restores %s", prog, name), retry: retry})
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return code
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "restore %q of database %q from backup %q started; check \"%s backups restores %s\" for status\n", started.ID, name, backupID, prog, name)
	})
}

// restorePickIsTTY is a variable so tests can feed a pick without a terminal.
var restorePickIsTTY = isTerminal

// pickRestoreBackup lists the succeeded backups newest first and returns the chosen id; empty input cancels.
func pickRestoreBackup(ctx context.Context, client *apiclient.Client, prog, name string, stdin io.Reader, stderr io.Writer) (string, error) {
	history, err := client.ListBackups(ctx, name, apiclient.ListBackupsOptions{Limit: 50})
	if err != nil {
		return "", fmt.Errorf("list backups for database %q: %w", name, err)
	}
	sort.SliceStable(history, func(i, j int) bool { return history[i].StartedAt > history[j].StartedAt })
	var rows []string
	ids := map[string]string{}
	for _, h := range history {
		if h.Status != "succeeded" {
			continue
		}
		row := h.StartedAt + "  " + h.ID
		rows = append(rows, row)
		ids[row] = h.ID
	}
	if len(rows) == 0 {
		return "", newValidationError("database %q has no succeeded backup to restore from; see \"%s backups list %s\"", name, prog, name)
	}
	row, ok := pickName(rows, stdin, stderr, "a backup")
	if !ok {
		return "", newValidationError("cancelled")
	}
	return ids[row], nil
}

// Matches the label the server gives the backup it takes before a restore.
const preRestoreBackupLabel = "Before restore"

// newestSucceededBackup picks the succeeded backup that started last; started_at is RFC 3339 so it sorts as text.
// Pre-restore backups hold replaced data and empty ones hold none, so only --backup picks them.
func newestSucceededBackup(history []apiclient.BackupHistoryResource) (string, bool) {
	var best *apiclient.BackupHistoryResource
	for i := range history {
		h := &history[i]
		if h.Status == "succeeded" && !h.Empty && h.Label != preRestoreBackupLabel && (best == nil || h.StartedAt > best.StartedAt) {
			best = h
		}
	}
	if best == nil {
		return "", false
	}
	return best.ID, true
}

func backupsRestoreUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups restore <database> [--backup ID | --latest] [--confirm NAME] [flags]

Overwrites a live database's data in place from a previously succeeded
backup attempt. Destructive and not undoable short of restoring again
from a different backup. Requires typing the database's exact name to
confirm: pass it as --confirm, or leave --confirm off to be prompted for
it interactively (same "type the name" pattern the web UI's own restore
dialog uses). A missing or mismatched confirmation never starts a
restore. On a terminal, leaving off both --backup and --latest lists the
succeeded backups to pick from.

Flags:
  --backup string          id of a previously succeeded backup to restore from (required unless --latest or picked on a terminal)
  --latest                   restore from the newest succeeded backup instead of naming one
  --confirm string        must exactly equal <database> to skip the interactive prompt
  --database string        restore only this database of the backup (repeatable; default all)
  --pause-apps             stop the apps that use this database while restoring, then start them again
  --safety-backup          back up the current data first, and restore nothing if that fails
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
