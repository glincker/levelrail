package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const databasesRotatePasswordLabel = "databases rotate-password"

func runDatabasesRotatePassword(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var dryRun, status, linkCopies, leaveCopies bool
	var everyDays int
	usage := "databases rotate-password <database> [--link-copies] [--leave-copies] [--dry-run | --status | --every-days N] [flags]\n\n" +
		"Rotates the database owner password in the engine, verifies a real login,\n" +
		"switches the stored credential and restarts the linked apps. A failed\n" +
		"verification restores the old password. --dry-run lists the apps that would\n" +
		"restart and the apps that hold a copy of the password. --link-copies turns\n" +
		"those copies into links before the rotation, --leave-copies rotates although\n" +
		"some keep the old password. --every-days sets the automatic schedule (0 turns\n" +
		"it off). A real rotation and --dry-run ask for your password (and\n" +
		"authenticator code)."
	c, code, ok := parseDBAccess(prog, databasesRotatePasswordLabel, usage, args, 1, "a database name", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.BoolVar(&dryRun, "dry-run", false, "show what would restart without changing anything")
		fs.BoolVar(&linkCopies, "link-copies", false, "turn copies of the password in app variables into database links first")
		fs.BoolVar(&leaveCopies, "leave-copies", false, "rotate although some apps keep a copy of the old password and lose the database")
		fs.BoolVar(&status, "status", false, "show the last rotation, its age and the schedule")
		fs.IntVar(&everyDays, "every-days", -1, "rotate automatically every N days (0 turns it off)")
	})
	if !ok {
		return code
	}
	name := strings.TrimSpace(c.rest[0])
	ctx := context.Background()
	render := func(res apiclient.DatabasePasswordRotation) int {
		return c.result(res, func() { printDatabasePasswordRotation(stdout, res) })
	}
	switch {
	case everyDays >= 0:
		res, err := c.client.SetDatabasePasswordRotationInterval(ctx, name, everyDays)
		if err != nil {
			return c.fail(fmt.Errorf("set password rotation schedule for database %q: %w", name, err))
		}
		return render(res)
	case status:
		res, err := c.client.GetDatabasePasswordRotation(ctx, name)
		if err != nil {
			return c.fail(fmt.Errorf("get password rotation for database %q: %w", name, err))
		}
		return render(res)
	case dryRun:
		res, err := c.client.PreviewDatabasePasswordRotation(ctx, name)
		if err != nil {
			return c.fail(fmt.Errorf("preview password rotation for database %q: %w", name, err))
		}
		if !res.Supported {
			return render(res)
		}
		copies, _, err := findPasswordCopies(ctx, c.client, name, stderr)
		if err != nil {
			return c.fail(fmt.Errorf("find copies of the password of database %q: %w", name, err))
		}
		return c.result(databasePasswordDryRun{res, copies}, func() {
			printDatabasePasswordRotation(stdout, res)
			printPasswordCopies(stdout, copies)
		})
	}
	res, err := rotateWithCopies(ctx, c.client, name, linkCopies, leaveCopies, stderr)
	if err != nil {
		return c.fail(fmt.Errorf("rotate password of database %q: %w", name, err))
	}
	return render(res)
}

func printDatabasePasswordRotation(out io.Writer, r apiclient.DatabasePasswordRotation) {
	_, _ = fmt.Fprintf(out, "database:  %s (%s)\n", r.Database, r.Engine)
	if !r.Supported {
		_, _ = fmt.Fprintf(out, "rotation:  not available: %s\n", r.Reason)
		return
	}
	changed := "never recorded"
	if r.LastChangedAt != "" && r.AgeDays != nil {
		changed = fmt.Sprintf("%s (%d days ago)", r.LastChangedAt, *r.AgeDays)
	}
	_, _ = fmt.Fprintf(out, "changed:   %s\n", changed)
	_, _ = fmt.Fprintf(out, "state:     %s\n", r.State)
	if r.LastError != "" && r.Waiting == "" {
		_, _ = fmt.Fprintf(out, "last note: %s\n", r.LastError)
	}
	switch r.Waiting {
	case "password_copies":
		_, _ = fmt.Fprintln(out, "waiting:   a saved copy of this password is still in use, see --dry-run")
	case "copy_check_failed":
		_, _ = fmt.Fprintln(out, "waiting:   the check before the rotation failed")
	case "protected_apps":
		_, _ = fmt.Fprintln(out, "waiting:   an app it would restart is protected or has changes waiting for approval, see --dry-run")
	case "emergency_lock":
		_, _ = fmt.Fprintln(out, "waiting:   an emergency lock is on")
	}
	schedule := "off"
	if r.IntervalDays > 0 {
		schedule = fmt.Sprintf("every %d days, next %s", r.IntervalDays, r.NextDue)
	}
	_, _ = fmt.Fprintf(out, "schedule:  %s\n", schedule)
	if r.RotatedAt != "" {
		_, _ = fmt.Fprintf(out, "rotated:   %s\n", r.RotatedAt)
	}
	if len(r.RestartedApps) > 0 {
		_, _ = fmt.Fprintf(out, "restarted: %s\n", strings.Join(r.RestartedApps, ", "))
	} else if len(r.Apps) > 0 {
		_, _ = fmt.Fprintf(out, "will restart: %s\n", strings.Join(r.Apps, ", "))
	}
	if len(r.NotRestartedApps) > 0 {
		_, _ = fmt.Fprintf(out, "NOT restarted, restart them by hand: %s\n", strings.Join(r.NotRestartedApps, ", "))
	}
	if len(r.RestartingApps) > 0 {
		_, _ = fmt.Fprintf(out, "still restarting: %s (check again with --status)\n", strings.Join(r.RestartingApps, ", "))
	}
	if len(r.SuspendedApps) > 0 {
		_, _ = fmt.Fprintf(out, "suspended, pick it up on start: %s\n", strings.Join(r.SuspendedApps, ", "))
	}
}
