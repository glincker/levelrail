package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const maintainPollInterval = 2 * time.Second

// maintainWaitTimeout is how long databases maintain follows a run.
const maintainWaitTimeout = time.Hour

func splitTableName(s string) (schema, table string) {
	// ref: e029a61cff2d
	if schema, table, ok := strings.Cut(s, "."); ok {
		return schema, table
	}
	return "public", s
}

// waitMaintenance polls until the run leaves the running state.
func waitMaintenance(ctx context.Context, client *apiclient.Client, db, id string, progress io.Writer, timeout time.Duration) (apiclient.MaintenanceRun, error) {
	deadline := time.Now().Add(timeout)
	for {
		list, err := client.ListDatabaseMaintenance(ctx, db)
		if err != nil {
			return apiclient.MaintenanceRun{}, fmt.Errorf("read maintenance of %q: %w", db, err)
		}
		found := false
		for _, r := range list.Runs {
			if r.ID != id {
				continue
			}
			found = true
			if r.State != "running" {
				return r, nil
			}
			if r.Percent != nil {
				_, _ = fmt.Fprintf(progress, "%d%%\n", *r.Percent)
			}
		}
		if !found {
			return apiclient.MaintenanceRun{}, fmt.Errorf("maintenance run %q is no longer listed", id)
		}
		if time.Now().After(deadline) {
			return apiclient.MaintenanceRun{}, fmt.Errorf("maintenance run %q is still running after %s; it keeps running, check it with: %s databases maintain %s", id, timeout, cliProg, shellWord(db))
		}
		time.Sleep(maintainPollInterval)
	}
}

func runDatabasesMaintain(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases maintain", "print the result as JSON", stderr)
	table := fs.String("table", "", "schema.table to work on (schema defaults to public)")
	action := fs.String("action", "", "vacuum_analyze, analyze, vacuum_full or reindex")
	confirm := fs.String("confirm", "", "the table name, required for vacuum_full")
	cancel := fs.String("cancel", "", "cancel the run with this id")
	noWait := fs.Bool("no-wait", false, "start and return without waiting")
	timeout := fs.Duration("timeout", maintainWaitTimeout, "stop waiting after this long; the run keeps going")
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	db, ok := requireOneArg(fs, stderr, prog, "databases maintain", "database name")
	if !ok {
		return exitUsage
	}
	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }

	show := func(run apiclient.MaintenanceRun) int {
		code := render(stdout, stderr, of, run, func() {
			_, _ = fmt.Fprintf(stdout, "%s %s.%s: %s %s\n", run.Action, run.Schema, run.Table, run.State, run.Error)
		})
		if code == exitOK && run.State == "failed" {
			return exitUsage
		}
		return code
	}
	switch {
	case *cancel != "":
		run, err := client.CancelDatabaseMaintenance(ctx, db, *cancel)
		if err != nil {
			return fail(fmt.Errorf("cancel maintenance: %w", err))
		}
		return show(run)
	case *action == "" && *table == "":
		list, err := client.ListDatabaseMaintenance(ctx, db)
		if err != nil {
			return fail(fmt.Errorf("list maintenance of %q: %w", db, err))
		}
		return render(stdout, stderr, of, list, func() {
			for _, r := range list.Runs {
				_, _ = fmt.Fprintf(stdout, "%-18s %-15s %s.%-30s %s\n", r.ID, r.Action, r.Schema, r.Table, r.State)
			}
		})
	case *action == "" || *table == "":
		return fail(newValidationError("--table and --action go together"))
	}
	schema, name := splitTableName(*table)
	run, err := client.StartDatabaseMaintenance(ctx, db, apiclient.MaintenanceRequest{Schema: schema, Table: name, Action: *action, Confirm: *confirm})
	if err != nil {
		return fail(fmt.Errorf("start maintenance on %q: %w", db, err))
	}
	if !*noWait {
		if run, err = waitMaintenance(ctx, client, db, run.ID, stderr, *timeout); err != nil {
			return fail(err)
		}
	}
	return show(run)
}
