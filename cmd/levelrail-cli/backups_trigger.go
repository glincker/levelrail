package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Asynchronous: returns once the attempt is recorded, so check backups list for the outcome.
func runBackupsTrigger(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backups trigger", "print the started backup attempt as JSON to stdout and nothing else", stderr)
	var targetID string
	fs.StringVar(&targetID, "target", "", "backup target id to back up to (default: the only configured target)")
	var label string
	fs.StringVar(&label, "label", "", "short name for this backup, shown in backups list")
	waitP, timeoutP := opWaitFlags(fs, "backup")
	allP := fs.Bool("all", false, "back up every database that has a backup target")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupsTriggerUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}

	if *allP {
		if len(fs.Args()) != 0 {
			_, _ = fmt.Fprintf(stderr, "%s: backups trigger --all takes no database name\n\n", prog)
			fs.Usage()
			return exitUsage
		}
		waitTimeout, err := opWaitLimit(waitP, timeoutP)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		return runBackupsTriggerAll(context.Background(), client, targetID, label, waitTimeout, jsonOut, of, stdout, stderr)
	}

	rest := fillName(fs, stderr, prog, "backups trigger", "a database name", fs.Args())
	if len(rest) != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: backups trigger requires exactly one database name\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name := rest[0]
	var waitTimeout time.Duration
	if *waitP {
		d, err := parseOpTimeout(*timeoutP)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		waitTimeout = d
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	if targetID == "" {
		id, err := soleBackupTarget(context.Background(), client, prog)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		targetID = id
	}

	started, err := client.TriggerBackupLabeled(context.Background(), name, targetID, label)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("trigger backup for database %q: %w", name, err))
	}

	if *waitP {
		final, code, werr := waitedBackup(client, name, started, waitTimeout)
		if werr != nil {
			return reportError(stdout, stderr, jsonOut, withResume(fmt.Errorf("wait for backup %q: %w", started.ID, werr), prog+" backups list "+name))
		}
		if err := renderResult(stdout, of.Format, of.Query, final, func() {
			_, _ = fmt.Fprintf(stdout, "backup %q for database %q: %s\n", final.ID, name, waitedStatus(final.Status, code))
			printWaitBackupFailure(stdout, prog, final)
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return code
	}

	return writeResult(stdout, stderr, of, started, func() {
		_, _ = fmt.Fprintf(stdout, "backup %q for database %q started; check \"%s backups list %s\" for status\n", started.ID, name, prog, name)
	})
}

const opWaitPollInterval = 3 * time.Second

// opWaitFlags registers --wait and --timeout (same 5m default as "apps wait") on a backup or restore verb.
func opWaitFlags(fs interface {
	BoolVar(p *bool, name string, value bool, usage string)
	StringVar(p *string, name string, value string, usage string)
}, what string) (wait *bool, timeout *string) {
	wait, timeout = new(bool), new(string)
	fs.BoolVar(wait, "wait", false, "block until the "+what+" finishes; exit 0 succeeded, 5 failed, 6 timed out")
	fs.StringVar(timeout, "timeout", "5m", "with --wait, give up and exit 6 after this long")
	return wait, timeout
}

// waitForOperation polls fetch until status reports succeeded or failed, returning the exit code that
// "apps wait" uses (0, exitDeployFailed, exitDeployTimeout). A fetch error is returned as is.
func waitForOperation[T any](ctx context.Context, timeout, interval time.Duration, initial T, status func(T) string, fetch func(context.Context) (T, bool, error)) (T, int, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cur := initial
	guard := newPollGuard()
	for {
		got, found, err := fetch(ctx)
		switch {
		case err == nil:
			guard.ok()
		case ctx.Err() != nil:
			return cur, exitDeployTimeout, nil
		default:
			if stop := guard.failed(err); stop != nil {
				return cur, exitOK, stop
			}
		}
		if err == nil && found {
			cur = got
			switch status(cur) {
			case "succeeded":
				return cur, exitOK, nil
			case "failed", "canceled", "error":
				return cur, exitDeployFailed, nil
			}
		}
		select {
		case <-ctx.Done():
			return cur, exitDeployTimeout, nil
		case <-time.After(interval):
		}
	}
}

// waitedStatus is the plain-text outcome line for a waited operation.
func waitedStatus(status string, code int) string {
	if code == exitDeployTimeout {
		return "timed out while " + status
	}
	return status
}

// parseOpTimeout validates --timeout for the wait flags.
func parseOpTimeout(s string) (time.Duration, error) {
	d, err := parseDurationOrZero(s)
	if err != nil || d <= 0 {
		return 0, newValidationError("--timeout must be a valid positive duration, got %q", s)
	}
	return d, nil
}

// opWaitLimit validates the wait flags before anything starts; 0 means do not wait.
func opWaitLimit(wait *bool, timeout *string) (time.Duration, error) {
	if !*wait {
		return 0, nil
	}
	return parseOpTimeout(*timeout)
}

// listedAttempt is what waiting needs from one row of an attempt list.
type listedAttempt struct{ id, status, err string }

// waitNext names the commands to run after a waited restore that did not succeed.
type waitNext struct{ history, retry string }

// printWaitNext prints nothing on success, and no retry while the restore may still be running.
func printWaitNext(out io.Writer, code int, next waitNext) {
	if code == exitOK {
		return
	}
	_, _ = fmt.Fprintf(out, "  history: %s\n", next.history)
	if code == exitDeployFailed {
		_, _ = fmt.Fprintf(out, "  retry:   %s\n", next.retry)
	}
}

// finishListedWait polls an attempt list until the started attempt ends, prints it and returns the wait exit code.
func finishListedWait[T any](stdout, stderr io.Writer, jsonOut bool, of outputFlags, label string, started T, timeout time.Duration, view func(T) listedAttempt, list func(context.Context) ([]T, error), next ...waitNext) int {
	id := view(started).id
	final, code, err := waitForOperation(context.Background(), timeout, opWaitPollInterval, started,
		func(v T) string { return view(v).status },
		func(ctx context.Context) (T, bool, error) {
			rows, err := list(ctx)
			if err != nil {
				return started, false, err
			}
			for _, r := range rows {
				if view(r).id == id {
					return r, true, nil
				}
			}
			return started, false, nil
		})
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("wait for %s %q: %w", label, id, err))
	}
	printed := writeResult(stdout, stderr, of, final, func() {
		_, _ = fmt.Fprintf(stdout, "%s %q: %s\n", label, id, waitedStatus(view(final).status, code))
		printWaitError(stdout, view(final).err)
		for _, n := range next {
			printWaitNext(stdout, code, n)
		}
	})
	if printed != exitOK {
		return printed
	}
	return code
}

// waitedBackup polls one database backup attempt by id.
func waitedBackup(client *Client, name string, started apiclient.BackupHistoryResource, timeout time.Duration) (apiclient.BackupHistoryResource, int, error) {
	return waitForOperation(context.Background(), timeout, opWaitPollInterval, started,
		func(b apiclient.BackupHistoryResource) string { return b.Status },
		func(ctx context.Context) (apiclient.BackupHistoryResource, bool, error) {
			list, err := client.ListBackups(ctx, name, apiclient.ListBackupsOptions{Limit: 50})
			if err != nil {
				return started, false, err
			}
			for _, b := range list {
				if b.ID == started.ID {
					return b, true, nil
				}
			}
			return started, false, nil
		})
}

// soleBackupTarget returns the only configured target's id, or says how to choose when there are none or several.
func soleBackupTarget(ctx context.Context, client *Client, prog string) (string, error) {
	targets, err := client.ListBackupTargets(ctx)
	if err != nil {
		return "", fmt.Errorf("list backup targets: %w", err)
	}
	switch len(targets) {
	case 1:
		return targets[0].ID, nil
	case 0:
		return "", newValidationError("no backup target is configured yet; create one with \"%s backup-targets create -h\" or in the dashboard under Backups, then retry", prog)
	}
	ids := make([]string, 0, len(targets))
	for _, t := range targets {
		ids = append(ids, t.ID+" ("+t.Name+")")
	}
	return "", newValidationError("%d backup targets exist, pick one with --target: %s", len(targets), strings.Join(ids, ", "))
}

func backupsTriggerUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backups trigger <database> [--target ID] [--label TEXT] [flags]
  %[1]s backups trigger --all [--target ID] [--label L] [--wait] [--timeout D]   every database; ones with no target are listed as skipped

Starts a manual backup of an existing database and returns as soon as
the attempt is recorded and under way (asynchronous; the real dump and
upload have not necessarily finished by the time this returns). Check
"%[1]s backups list <database>" to see whether it succeeded.

Flags:
  --target string          backup target id to back up to (default: the only configured target)
  --label string           short name for this backup, shown in backups list (up to 80 characters)
  --wait                   block until the backup finishes; exit 0 succeeded, 5 failed, 6 timed out
  --timeout string         with --wait, give up and exit 6 after this long (default 5m)
  --token string           API token (default: %[2]s env var, then the credentials file)
  --api-url string        control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string        named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                     print the started backup attempt as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
