package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const statusSucceeded = "succeeded"

// runBackupsRestoreTable copies one table of a backup into a new table. The plan is always shown first.
func runBackupsRestoreTable(prog string, args []string, stdin io.Reader, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 0185b019edba
	var backupID, as, confirm string
	var latest, dryRun bool
	var waitP *bool
	var timeoutP *string
	c, code, ok := parseDBAccess(prog, "backups restore-table", "backups restore-table <database> [<schema>.]<table> (--backup ID | --latest) [flags]", args, 2, "a database and a table", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&backupID, "backup", "", "id of a succeeded backup to take the table from (required unless --latest)")
		fs.BoolVar(&latest, "latest", false, "use the newest succeeded backup")
		fs.StringVar(&as, "as", "", "name of the new table (default: <table>_restored_<date>)")
		fs.BoolVar(&dryRun, "dry-run", false, "only show the plan")
		fs.StringVar(&confirm, "confirm", "", "must equal the database name to skip the interactive prompt")
		waitP, timeoutP = opWaitFlags(fs, "restore")
	})
	if !ok {
		return code
	}
	if latest == (backupID != "") {
		return c.fail(newValidationError("pass either --backup ID or --latest"))
	}
	limit, err := opWaitLimit(waitP, timeoutP)
	if err != nil {
		return c.fail(err)
	}
	ctx, name := context.Background(), c.rest[0]
	schema, table, found := strings.Cut(c.rest[1], ".")
	if !found {
		schema, table = "public", schema
	}
	if latest {
		history, err := c.client.ListBackups(ctx, name, apiclient.ListBackupsOptions{Limit: 50})
		if err != nil {
			return c.fail(fmt.Errorf("list backups for database %q: %w", name, err))
		}
		if backupID, ok = newestSucceededBackup(history); !ok {
			return c.fail(newValidationError("database %q has no succeeded backup", name))
		}
	}
	in := apiclient.TableRestoreRequest{BackupID: backupID, Schema: schema, Table: table, NewTable: as}
	plan, err := c.client.PlanTableRestore(ctx, name, in)
	if err != nil {
		return c.fail(fmt.Errorf("backups restore-table: %w", err))
	}
	if dryRun {
		return c.result(plan, func() { printTableRestorePlan(stdout, plan) })
	}
	printTableRestorePlan(stderr, plan)
	if err := confirmDatabaseName(name, confirm, fmt.Sprintf("This adds one table to database %s.", name), stdin, stderr); err != nil {
		return c.fail(err)
	}
	in.NewTable, in.PlanHash, in.Confirm = plan.NewTable, plan.PlanHash, name
	run, err := c.client.StartTableRestore(ctx, name, in)
	if err != nil {
		return c.fail(fmt.Errorf("backups restore-table: %w", err))
	}
	if limit == 0 {
		return c.result(run, func() {
			_, _ = fmt.Fprintf(stdout, "table restore %q started; check \"%s backups table-restores %s\" for status\n", run.ID, prog, name)
		})
	}
	run, code, err = waitForOperation(ctx, limit, opWaitPollInterval, run,
		func(v apiclient.TableRestoreResource) string { return v.Status },
		func(ctx context.Context) (apiclient.TableRestoreResource, bool, error) {
			rows, err := c.client.ListTableRestores(ctx, name)
			if err != nil {
				return run, false, err
			}
			for _, v := range rows {
				if v.ID == run.ID {
					return v, true, nil
				}
			}
			// The row exists before the start is answered, so a missing one means the server restarted.
			return run, false, errors.New("the server restarted during this restore; check whether " + plan.Schema + "." + plan.NewTable + " exists before you run it again")
		})
	if err != nil {
		return c.fail(fmt.Errorf("wait for table restore %q: %w", run.ID, err))
	}
	if printed := c.result(run, func() { printTableRestore(stdout, run) }); printed != exitOK {
		return printed
	}
	return code
}

// runBackupsTableRestores lists the table restores of one database.
func runBackupsTableRestores(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	c, code, ok := parseDBAccess(prog, "backups table-restores", "backups table-restores <database> [flags]", args, 1, "a database", stdout, stderr, lookupEnv, nil)
	if !ok {
		return code
	}
	rows, err := c.client.ListTableRestores(context.Background(), c.rest[0])
	if err != nil {
		return c.fail(fmt.Errorf("list table restores for database %q: %w", c.rest[0], err))
	}
	return c.result(rows, func() {
		if len(rows) == 0 {
			_, _ = fmt.Fprintln(stdout, "no table restores since the server started")
		}
		for _, r := range rows {
			printTableRestore(stdout, r)
		}
	})
}

func printTableRestorePlan(w io.Writer, p apiclient.TableRestorePlan) {
	_, _ = fmt.Fprintf(w, "backup %s, taken %s\n%s.%s -> new table %s.%s\n", p.BackupID, p.BackupTaken, p.Schema, p.Table, p.Schema, p.NewTable)
	switch {
	case !p.TableExists:
		_, _ = fmt.Fprintf(w, "%s.%s is not in the database today\n", p.Schema, p.Table)
	case p.EstimatedRows != nil:
		_, _ = fmt.Fprintf(w, "%s.%s stays as it is, about %d rows today\n", p.Schema, p.Table, *p.EstimatedRows)
	default:
		_, _ = fmt.Fprintf(w, "%s.%s stays as it is\n", p.Schema, p.Table)
	}
	_, _ = fmt.Fprintf(w, "not copied: %s\nneeds about %d MB of disk while it runs\n", strings.Join(p.NotCopied, ", "), p.ScratchBytes>>20)
}

func printTableRestore(w io.Writer, r apiclient.TableRestoreResource) {
	_, _ = fmt.Fprintf(w, "%s  %s.%s -> %s.%s  %s", r.ID, r.Schema, r.Table, r.Schema, r.NewTable, r.Status)
	if r.Status == statusSucceeded && r.Rows != nil {
		_, _ = fmt.Fprintf(w, ", %d rows", *r.Rows)
	}
	if r.Error != "" {
		_, _ = fmt.Fprintf(w, ": %s", r.Error)
	}
	_, _ = fmt.Fprintln(w)
}
