package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/apiclient"
)

// databaseRetirePlan is what the user confirms, and the result once it ran.
type databaseRetirePlan struct {
	Database     apiclient.UnusedDatabase `json:"database"`
	BackupTarget string                   `json:"backup_target"`
	// PlanID covers the database as the server sees it and the backup target.
	PlanID   string `json:"plan_id"`
	Stopped  bool   `json:"stopped"`
	BackupID string `json:"backup_id,omitempty"`
	// Start and Delete are printed, never run.
	Start  string `json:"start,omitempty"`
	Delete string `json:"delete,omitempty"`
}

func runDatabasesRetire(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b875d3db06cf
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "databases retire", "print the plan or the result as JSON to stdout and nothing else", stderr)
	var dryRun bool
	var target, confirm, planID, timeout string
	fs.StringVar(&target, "target", "", "backup target id (default: the database's own target, then the only configured one)")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and its id, change nothing")
	fs.StringVar(&confirm, "confirm", "", "must equal <name>, instead of typing it; needs --plan")
	fs.StringVar(&planID, "plan", "", "plan id printed by --dry-run; refused when anything in the plan changed since")
	fs.StringVar(&timeout, "timeout", "30m", "how long to wait for the backup")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, databasesRetireUsage(prog)) }
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos, ok := requireArgs(fs, stderr, prog, "databases retire", "<name>", 1)
	if !ok {
		return exitUsage
	}
	name := pos[0]
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	limit, err := parseOpTimeout(timeout)
	if err != nil {
		return fail(err)
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	plan, err := planDatabaseRetire(ctx, client, prog, name, target)
	if err != nil {
		return fail(err)
	}
	if dryRun {
		return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
			printDatabaseRetirePlan(stdout, plan)
			_, _ = fmt.Fprintf(stdout, "plan id: %s\nnothing was changed\n", plan.PlanID)
		})
	}
	printDatabaseRetirePlan(stderr, plan)
	if err := confirmDatabaseRetire(plan, confirm, planID, os.Stdin, stderr); err != nil {
		return fail(err)
	}
	// The prompt can stay open for long, so what was confirmed is read again.
	now, err := planDatabaseRetire(ctx, client, prog, name, target)
	if err != nil {
		return fail(err)
	}
	if now.PlanID != plan.PlanID {
		return fail(newValidationError("the database changed since the plan was shown, so nothing was done: run the command again"))
	}

	backupID, err := pickExportBackup(ctx, client, prog, name, plan.BackupTarget, false, limit, exportPollInterval(lookupEnv), stderr)
	if err != nil {
		return fail(fmt.Errorf("database %q was not stopped: %w", name, err))
	}
	if err := client.SetBackupPinned(ctx, name, backupID, true); err != nil {
		return fail(fmt.Errorf("database %q was not stopped, its backup %s could not be protected from cleanup: %w", name, backupID, err))
	}
	// The server checks every use again and refuses if anything changed during the backup.
	stopped, err := client.StopUnusedDatabase(ctx, name, plan.Database.PlanID, backupID)
	if err != nil {
		return fail(fmt.Errorf("stop database %q (backup %s was taken and is kept): %w", name, backupID, err))
	}
	if !stopped.Suspended {
		return fail(fmt.Errorf("the server did not stop database %q; backup %s was taken and is kept", name, backupID))
	}
	plan.Stopped, plan.BackupID = true, backupID
	flags := goBackFlags(apiURLFlag, profileFlag)
	plan.Start = quoteArgv(append([]string{prog, "databases", "start", name}, flags...))
	plan.Delete = quoteArgv(append([]string{prog, "databases", "delete", name}, flags...))
	return writeScheduledTaskResult(stdout, stderr, of, plan, func() {
		_, _ = fmt.Fprintf(stdout, `%s is stopped. Its data and backup %s are kept, and the backup is pinned.
start it again:
  %s
delete it later, only when you are sure:
  %s
`, name, backupID, plan.Start, plan.Delete)
	})
}

// planDatabaseRetire asks the server, which sees every use, and refuses a database it does not list as unused.
func planDatabaseRetire(ctx context.Context, client *Client, prog, name, target string) (databaseRetirePlan, error) {
	var plan databaseRetirePlan
	rep, err := client.UnusedReport(ctx)
	if err != nil {
		return plan, fmt.Errorf("check what uses database %q: %w", name, err)
	}
	if rep.Databases == nil {
		return plan, newValidationError("this server cannot check whether a database is in use: upgrade it first")
	}
	if rep.DatabasesNote != "" {
		return plan, newValidationError("%s", rep.DatabasesNote)
	}
	if i := slices.IndexFunc(rep.DatabasesKept, func(k apiclient.UnusedKeptDatabase) bool { return k.Name == name }); i >= 0 {
		return plan, newValidationError("database %q is or may be in use, so it was not stopped: %s", name, describeDatabaseUses(rep.DatabasesKept[i]))
	}
	i := slices.IndexFunc(rep.Databases, func(d apiclient.UnusedDatabase) bool { return d.Name == name })
	if i < 0 {
		return plan, newValidationError("no managed database named %q", name)
	}
	plan.Database = rep.Databases[i]
	if plan.BackupTarget = target; plan.BackupTarget == "" {
		plan.BackupTarget = plan.Database.BackupTargetID
	}
	if plan.BackupTarget == "" {
		if plan.BackupTarget, err = soleBackupTarget(ctx, client, prog); err != nil {
			return plan, err
		}
	}
	sum := sha256.Sum256([]byte(plan.Database.PlanID + "\x00" + plan.BackupTarget))
	plan.PlanID = hex.EncodeToString(sum[:8])
	return plan, nil
}

func confirmDatabaseRetire(plan databaseRetirePlan, confirm, planID string, stdin *os.File, stderr io.Writer) error {
	name := plan.Database.Name
	if planID != "" && planID != plan.PlanID {
		return newValidationError("--plan %q is not the current plan, the database changed: look at it again with --dry-run", planID)
	}
	if confirm != "" && planID == "" {
		return newValidationError("--confirm needs --plan with the id that --dry-run prints")
	}
	if confirm == "" && (ciMode || !isTerminal(stdin)) {
		return newValidationError("stopping a database needs confirmation but input is disabled: run with --dry-run, then pass --confirm %s --plan ID", name)
	}
	return confirmDatabaseName(name, confirm, fmt.Sprintf("this backs up database %q and stops it", name), stdin, stderr)
}

func printDatabaseRetirePlan(w io.Writer, plan databaseRetirePlan) {
	d := plan.Database
	schedule := "none"
	if d.BackupSchedule != "" {
		schedule = d.BackupSchedule + " (pauses while it is stopped)"
	}
	_, _ = fmt.Fprintf(w, `%s (%s %s): %s
  1. take a new backup of its main database to target %s and pin it
  2. stop the database, only if the backup succeeds and it is still not used
  backup schedule: %s
  nothing is deleted: its data stays on the server and it can be started again
  a client that connects less than once in %d days, or only for a moment, may not have been seen
`, d.Name, d.Engine, d.Version, d.Why, plan.BackupTarget, schedule, d.QuietDays)
}

func databasesRetireUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s databases retire <name> [flags]

Backs up and stops a running database that nothing is known to use. It never
deletes: the data stays on the server and "databases start" brings it back.

The server lists what may use the database: apps (also through secrets, files
and shared variables), stacks, a public port, scheduled SQL, logins, previews,
branches, read copies, and connections or writes in the last days (the runtime
setting unused.idle_days). Other logical databases on the same server count too,
because a backup covers only the main one. With any of them the command refuses and says which.
It also refuses when you cannot see every app, and for engines whose connections
are not measured (only PostgreSQL is).

The plan is shown first and you type the name to go on. In a script run it with
--dry-run, then again with --confirm <name> --plan ID. If the backup fails the
database keeps running.

Flags:
  --target string    backup target id (default: the database's own target, then the only configured one)
  --dry-run          print the plan and its id, change nothing
  --confirm string   must equal <name>, instead of typing it; needs --plan
  --plan string      plan id printed by --dry-run; refused when anything in the plan changed since
  --timeout string   how long to wait for the backup (default 30m)
  --token string     API token (default: %[2]s env var, then the credentials file)
  --api-url string   control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string   named credentials profile to read (overrides APP_PROFILE, default "default")
  --json             print the plan or the result as JSON to stdout, nothing else
  --output string    output format: json, ndjson, yaml, table, wide, text or name
  --query string     JMESPath expression to filter the result before printing
  -h, --help         show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
