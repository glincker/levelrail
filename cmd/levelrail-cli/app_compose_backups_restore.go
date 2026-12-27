package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"golang.org/x/term"

	"github.com/glincker/levelrail/internal/apiclient"
)

// composeRestoreIsTTY decides whether a prompt can be answered.
var composeRestoreIsTTY = func(r io.Reader) bool {
	f, ok := r.(*os.File)
	return ok && term.IsTerminal(int(f.Fd())) //nolint:gosec // a terminal file descriptor always fits an int
}

func appsBackupsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps backups services <app> [flags]
  %[1]s apps backups schedule set <app> <service> --target ID --cron EXPR [--retain N] [--retain-days N] [--timezone ZONE] [--disable] [flags]
  %[1]s apps backups schedule clear <app> <service> [flags]
  %[1]s apps backups schedule pause <app> <service> [flags]
  %[1]s apps backups schedule resume <app> <service> [flags]
  %[1]s apps backups runs <app> <service> [flags]
  %[1]s apps backups run <app> <service> --target ID [--wait] [--timeout 5m] [flags]
  %[1]s apps backups restore <app> <service> <run> [--yes] [--wait] [--timeout 5m] [flags]

services lists detected database services and their schedules. schedule
clear keeps existing backup objects. run --wait blocks until the backup
finishes and exits 0 succeeded, 5 failed or 6 timed out.

Replaces a compose database service's live data from one succeeded backup
run (postgres, mysql, mariadb). A safety dump of the current data is taken
first and the restore is abandoned if that dump fails. The command prints
a preview and asks you to type the confirm phrase; without --yes and
without a terminal it sends no restore request. restore --wait blocks until
the restore ends, with the same exit codes as run --wait. A timeout only
stops the waiting, the restore keeps running on the server. restore --wait reads
the outcome from the audit log, so it needs a token with the root ability; that
is checked first, and without it nothing is sent.

Flags:
  --yes     confirm without prompting (for scripts)
  --dry-run show the run and the service data it would replace, send no restore, exit 0
  --wait    with run or restore, block until it finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout with --wait, give up and exit 6 after this long (default 5m)
%[2]s`, prog, commonFlagsHelp)
}

func runAppsBackups(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	if len(args) == 0 {
		_, _ = fmt.Fprint(stderr, appsBackupsUsage(prog))
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprint(stdout, appsBackupsUsage(prog))
		return exitOK
	case "services":
		return runAppsBackupsServices(prog, args[1:], stdout, stderr, lookupEnv)
	case "schedule":
		return runAppsBackupsSchedule(prog, args[1:], stdout, stderr, lookupEnv)
	case "runs":
		return runAppsBackupsRuns(prog, args[1:], stdout, stderr, lookupEnv)
	case "run":
		return runAppsBackupsRun(prog, args[1:], stdout, stderr, lookupEnv)
	case "restore":
		return runAppsBackupsRestore(prog, args[1:], stdout, stderr, lookupEnv, stdin)
	}
	_, _ = fmt.Fprintf(stderr, "%s: unknown apps backups subcommand %q\n\n%s", prog, args[0], appsBackupsUsage(prog))
	return exitUsage
}

func runAppsBackupsRestore(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool), stdin io.Reader) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps backups restore", "print the started restore as JSON to stdout and nothing else", stderr)
	yes := fs.Bool("yes", false, "confirm without prompting")
	dryRun := fs.Bool("dry-run", false, "show what the restore would overwrite and send nothing")
	waitP, timeoutP := opWaitFlags(fs, "restore")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsBackupsUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest, ok := requireArgs(fs, stderr, prog, "apps backups restore", "an app name, a service name and a run id", 3)
	if !ok {
		return exitUsage
	}
	app, service, run := rest[0], rest[1], rest[2]
	waitLimit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if *dryRun && waitLimit > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--dry-run cannot be combined with --wait, nothing is restored"))
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	if *dryRun {
		runs, err := client.ListComposeDBBackupRuns(ctx, app, service)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list backup runs of %s/%s: %w", app, service, err))
		}
		for _, r := range runs {
			if r.ID != run {
				continue
			}
			p := restorePreview{DryRun: true, BackupID: r.ID, CreatedAt: r.StartedAt, SizeBytes: r.SizeBytes, App: app, Volumes: []string{service}}
			if jsonOut {
				_ = writeJSONValue(stdout, p)
			} else {
				printRestorePreview(stdout, p)
			}
			return exitOK
		}
		return reportError(stdout, stderr, jsonOut, backupNotFoundError(run))
	}

	if waitLimit > 0 {
		// Prove the outcome is readable before anything is sent, so a denied caller starts nothing.
		if _, err := client.ComposeDBRestoreOutcome(ctx, app, service, run, ""); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("nothing was restored, --wait reads the outcome from the audit log (needs the root ability): %w", err))
		}
	}

	// The preview changes nothing server side, so it is safe before any confirmation.
	pv, err := client.RestoreComposeDBBackup(ctx, app, service, run, apiclient.ComposeDBRestoreRequest{Preview: true})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("preview restore of %s/%s: %w", app, service, err))
	}
	_, _ = fmt.Fprintf(stderr, "Restore %s/%s (%s) from run %q, object %q, %d bytes.\nThis replaces the live database. A safety dump is taken first.\n", app, service, pv.Engine, pv.RunID, pv.ObjectKey, pv.SizeBytes)

	if !*yes {
		if !composeRestoreIsTTY(stdin) {
			return reportError(stdout, stderr, jsonOut, newValidationError("not a terminal: pass --yes to restore, nothing was sent"))
		}
		_, _ = fmt.Fprintf(stderr, "Type %q to confirm: ", pv.ConfirmPhrase)
		line, rerr := bufio.NewReader(stdin).ReadString('\n')
		if rerr != nil && line == "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("read confirmation: %v", rerr))
		}
		if strings.TrimSpace(line) != pv.ConfirmPhrase {
			return reportError(stdout, stderr, jsonOut, newValidationError("confirmation does not match %q, refusing to restore", pv.ConfirmPhrase))
		}
	}

	started, err := client.RestoreComposeDBBackup(ctx, app, service, run, apiclient.ComposeDBRestoreRequest{Confirm: pv.ConfirmPhrase})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("restore %s/%s: %w", app, service, err))
	}
	if waitLimit > 0 {
		return waitComposeRestore(client, started, waitLimit, stdout, stderr, jsonOut, of)
	}
	if err := renderResult(stdout, of.Format, of.Query, started, func() {
		_, _ = fmt.Fprintf(stdout, "restore of %s/%s from run %q started; safety dump run is %q\n", app, service, run, started.SafetyRunID)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

// composeRestoreResult is a waited restore: the accepted restore plus how it ended.
type composeRestoreResult struct {
	apiclient.ComposeDBRestoreResource
	Status string `json:"status"`
}

func waitComposeRestore(client *Client, started apiclient.ComposeDBRestoreResource, limit time.Duration, stdout, stderr io.Writer, jsonOut bool, of outputFlags) int {
	_, _ = fmt.Fprintf(stderr, "restore started, safety dump run is %q; waiting for it to finish\n", started.SafetyRunID)
	app, service, run := started.App, started.Service, started.RunID
	res := composeRestoreResult{ComposeDBRestoreResource: started, Status: "running"}
	final, code, err := waitForOperation(context.Background(), limit, opWaitPollInterval, res,
		func(r composeRestoreResult) string { return r.Status },
		func(ctx context.Context) (composeRestoreResult, bool, error) {
			outcome, err := client.ComposeDBRestoreOutcome(ctx, app, service, run, started.SafetyRunID)
			if err != nil || outcome == "" {
				return res, false, err
			}
			done := res
			done.Status = outcome
			return done, true, nil
		})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for the restore of %s/%s, which keeps running: %w", app, service, err))
	}
	printed := writeScheduledTaskResult(stdout, stderr, of, final, func() {
		_, _ = fmt.Fprintf(stdout, "restore of %s/%s from run %q: %s\n", app, service, run, waitedStatus(final.Status, code))
	})
	if code == exitDeployFailed {
		_, _ = fmt.Fprintf(stderr, "the reason is in the control plane log; the data from before the restore is in safety dump run %q if that run succeeded\n", started.SafetyRunID)
	}
	if printed != exitOK {
		return printed
	}
	return code
}
