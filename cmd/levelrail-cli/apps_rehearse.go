package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	rehearsalPassed        = "passed"
	drillRunning           = "running"
	defaultRehearsalWait   = time.Hour
	defaultRehearsalPeriod = 2 * time.Second
)

// runAppsRehearse runs an app's migration against a temporary copy of its database and waits for the result.
func runAppsRehearse(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var req apiclient.MigrationRehearsalRequest
	var skip string
	var fromBackup, boot bool
	var timeout, wait, poll time.Duration
	c, code, ok := parseDBAccess(prog, "apps rehearse", "apps rehearse <app> [--image REF | --deploy ID] [flags]", args, 1, "an app name", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&fromBackup, "from-backup", false, "use the newest backup of the database instead of the live one; alone it only restores it, with no network")
		fs.BoolVar(&boot, "boot", false, "with --from-backup: migrate the restored copy, start the release against it and check its health")
		fs.StringVar(&req.Image, "image", "", "image to run the migration from (default: the image the app runs now)")
		fs.StringVar(&req.DeployID, "deploy", "", "use the image of this finished deploy instead of --image")
		fs.StringVar(&req.Database, "database", "", "database to copy, needed when the app is linked to more than one")
		fs.StringVar(&req.Command, "command", "", "command to run instead of the app's own migration command")
		fs.StringVar(&skip, "skip-env", "", "comma separated variables to leave out of the container")
		fs.DurationVar(&timeout, "timeout", 0, "how long the migration may run, for example 15m (default: the platform setting)")
		fs.DurationVar(&wait, "wait", defaultRehearsalWait, "how long to wait for the result, the copy included")
		fs.DurationVar(&poll, "poll", defaultRehearsalPeriod, "how often to check for the result")
	})
	if !ok {
		return code
	}
	if timeout < 0 || (timeout > 0 && timeout < time.Second) || wait <= 0 || poll <= 0 {
		return usageError(stderr, prog, "apps rehearse: --timeout must be at least 1s, --wait and --poll must be positive")
	}
	if boot && !fromBackup {
		return usageError(stderr, prog, "apps rehearse: --boot needs --from-backup")
	}
	if fromBackup && !boot && (req.Image != "" || req.DeployID != "" || req.Command != "" || skip != "" || timeout != 0) {
		return usageError(stderr, prog, "apps rehearse: --from-backup without --boot only takes --database, --wait and --poll")
	}
	req.TimeoutSeconds = int(timeout / time.Second)
	for _, k := range strings.Split(skip, ",") {
		if k = strings.TrimSpace(k); k != "" {
			req.SkipEnv = append(req.SkipEnv, k)
		}
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()

	app := c.rest[0]
	if boot {
		req.Source, req.Boot = "backup", true
	} else if fromBackup {
		return rehearseFromBackup(ctx, c, prog, app, req.Database, poll, stdout, stderr)
	}
	run, err := c.client.StartMigrationRehearsal(ctx, app, req)
	if err != nil {
		return c.fail(fmt.Errorf("apps rehearse %q: %w", app, err))
	}
	if boot {
		_, _ = fmt.Fprintf(stderr, "Restoring the backup of %s taken at %s and starting %s against it, cut off from every network\n", run.Database, run.BackupStartedAt, run.Image)
	} else {
		_, _ = fmt.Fprintf(stderr, "Copying database %s (%s) and running the migration from %s\n", run.Database, run.CopyMode, run.Image)
	}
	for !run.Finished() {
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(stderr, "%s: apps rehearse: stopped waiting for %s; it finishes on the server\n", prog, run.ID)
			return exitDeployTimeout
		case <-time.After(poll):
		}
		next, err := c.client.GetMigrationRehearsal(ctx, app, run.ID)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			return c.fail(fmt.Errorf("apps rehearse %q: %w", app, err))
		}
		run = next
	}
	if code := c.result(run, func() { printRehearsal(stdout, run) }); code != exitOK {
		return code
	}
	if run.Status != rehearsalPassed {
		return exitDeployFailed
	}
	return exitOK
}

func printRehearsal(w io.Writer, m apiclient.MigrationRehearsal) {
	if m.Output != "" {
		for _, line := range strings.Split(m.Output, "\n") {
			_, _ = fmt.Fprintln(w, safeTerminalText(line))
		}
		_, _ = fmt.Fprintln(w)
	}
	if d := m.SchemaDiff; d != nil {
		printSchemaChanges(w, apiclient.DatabaseBranchSchemaDiff{Branch: "the migrated copy", Against: m.Database, Summary: d.Summary, Changes: d.Changes, SQL: d.SQL, Truncated: d.Truncated})
		_, _ = fmt.Fprintln(w)
	}
	took := (time.Duration(m.DurationMS) * time.Millisecond).Round(10 * time.Millisecond)
	if m.BackupID != "" && m.Status == rehearsalPassed {
		_, _ = fmt.Fprintf(w, "The release is healthy on the backup of %s taken at %s: %s.\n", m.Database, m.BackupStartedAt, safeTerminalText(m.Health))
		if m.Reason != "" {
			_, _ = fmt.Fprintln(w, safeTerminalText(m.Reason))
		}
		return
	}
	if m.Status == rehearsalPassed {
		_, _ = fmt.Fprintf(w, "The migration passed on a copy of %s in %s.\n", m.Database, took)
		_, _ = fmt.Fprintln(w, "The time is a hint: a copy has no live traffic, so waiting for locks does not show.")
		return
	}
	_, _ = fmt.Fprintf(w, "The rehearsal did not pass: %s\n", safeTerminalText(m.Reason))
}

// rehearseFromBackup starts a restore of the newest backup and waits for its drill. Only a restore counts.
func rehearseFromBackup(ctx context.Context, c dbAccessCall, prog, app, database string, poll time.Duration, stdout, stderr io.Writer) int {
	started, err := c.client.StartBackupRehearsal(ctx, app, database)
	if err != nil {
		return c.fail(fmt.Errorf("apps rehearse %q: %w", app, err))
	}
	_, _ = fmt.Fprintf(stderr, "Restoring the backup of %s taken at %s, with no network\n", started.Database, started.BackupStartedAt)
	var drill apiclient.BackupDrillResource
	for drill.Status == "" || drill.Status == drillRunning {
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(stderr, "%s: apps rehearse: stopped waiting for drill %s; it finishes on the server\n", prog, started.DrillID)
			return exitDeployTimeout
		case <-time.After(poll):
		}
		next, err := c.client.GetBackupDrill(ctx, started.DrillID)
		if err != nil {
			if ctx.Err() != nil {
				continue
			}
			return c.fail(fmt.Errorf("apps rehearse %q: %w", app, err))
		}
		drill = next
	}
	passed := drill.Status == rehearsalPassed && drill.RestoreOK
	code := c.result(drill, func() {
		if passed {
			took := (time.Duration(drill.DurationMS) * time.Millisecond).Round(10 * time.Millisecond)
			_, _ = fmt.Fprintf(stdout, "The backup of %s restored in %s.\n", started.Database, took)
			return
		}
		_, _ = fmt.Fprintf(stdout, "The backup was not restored (%s at %s): %s\n", safeTerminalText(drill.Status), safeTerminalText(drill.Stage), safeTerminalText(drill.Error))
	})
	if code != exitOK {
		return code
	}
	if !passed {
		return exitDeployFailed
	}
	return exitOK
}
