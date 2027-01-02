package main

import (
	"bufio"
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Never touches the source database's data, so no --confirm gate is needed.
// The worst case is an extra database the operator can delete.
func runBackupsRestoreAsNew(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backups restore-as-new", "print the started clone-restore attempt as JSON to stdout and nothing else", stderr)
	var backupID, newName, version, projectID string
	fs.StringVar(&backupID, "backup", "", "id of a previously succeeded backup to restore from (required unless --latest or picked on a terminal)")
	latest := fs.Bool("latest", false, "restore from the newest succeeded backup instead of naming one")
	fs.StringVar(&newName, "new-name", "", "name for the brand-new database this backup is restored into (required)")
	fs.StringVar(&version, "version", "", "engine version for the new database (default: the source database's own current version)")
	fs.StringVar(&projectID, "project", "", "project id to assign the new database to")
	allDatabasesP := fs.Bool("all-databases", false, "also copy the other databases and the logins the backup holds (default: the main database only)")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupsRestoreAsNewUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	rest := fillName(fs, stderr, prog, "backups restore-as-new", "a database name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: backups restore-as-new requires exactly one database name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]

	if backupID != "" && *latest {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup and --latest are mutually exclusive"))
	}
	pick := backupID == "" && !*latest
	if pick && (ciMode || wantsMachineOutput(fs) || jsonOut || !restorePickIsTTY(stdin)) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--backup is required (or --latest)"))
	}
	if newName == "" {
		return reportError(stdout, stderr, jsonOut, newValidationError("--new-name is required"))
	}

	waitLimit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	switch {
	case *latest:
		history, err := client.ListBackups(context.Background(), name, apiclient.ListBackupsOptions{Limit: 50})
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backups for database %q: %w", name, err))
		}
		id, ok := newestSucceededBackup(history)
		if !ok {
			return reportError(stdout, stderr, jsonOut, newValidationError("database %q has no succeeded backup to restore from", name))
		}
		backupID = id
	case pick:
		id, err := pickRestoreBackup(context.Background(), client, prog, name, bufio.NewReader(stdin), stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		backupID = id
	}

	started, err := client.TriggerCloneRestore(context.Background(), name, triggerCloneRestoreRequest{
		BackupID:     backupID,
		NewName:      newName,
		Version:      version,
		ProjectID:    projectID,
		AllDatabases: *allDatabasesP,
	})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore database %q as new database %q: %w", name, newName, err))
	}
	if waitLimit > 0 {
		code := finishListedWait(stdout, stderr, jsonOut, of, "clone-restore", started, waitLimit,
			func(r apiclient.CloneRestoreResource) listedAttempt { return listedAttempt{r.ID, r.Status, r.Error} },
			func(ctx context.Context) ([]apiclient.CloneRestoreResource, error) {
				return client.ListCloneRestores(ctx, name)
			}, waitNext{
				history: fmt.Sprintf("%s backups clone-restores %s", prog, name),
				retry:   fmt.Sprintf("%s backups restore-as-new %s --backup %s --new-name %s", prog, name, backupID, newName),
			})
		if code == exitOK && !jsonOut && !wantsMachineOutput(fs) {
			printLinkNext(context.Background(), client, prog, newName, stderr)
		}
		return code
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "clone-restore %q of database %q from backup %q into new database %q started; check \"%s backups clone-restores %s\" for status\n", started.ID, name, backupID, newName, prog, name)
	})
}

func backupsRestoreAsNewUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups restore-as-new <database> [--backup ID | --latest] --new-name NAME [flags]

Creates a brand-new database and restores a previously succeeded backup
of <database> into it. Never touches <database>'s own live data: the
safe alternative to "backups restore" for testing a migration against
real data or standing up a staging copy. On a terminal, leaving off both
--backup and --latest lists the succeeded backups to pick from.

Flags:
  --backup string          id of a previously succeeded backup to restore from (required unless --latest or picked on a terminal)
  --latest                   restore from the newest succeeded backup instead of naming one
  --new-name string        name for the brand-new database (required)
  --version string         engine version for the new database (default: the source database's own current version)
  --project string         project id to assign the new database to
  --all-databases          also copy the other databases and the logins the backup holds (default: the main database only)
  --wait                   block until it finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout string         with --wait, give up and exit 6 after this long (default 5m)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the started clone-restore attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
