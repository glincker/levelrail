package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	moveKindDatabase = "database"
	moveKindVolume   = "volume"
	moveKindCompose  = "compose database"

	moveRetainDefaultKey = "backups.schedule_retain_default"
)

// moveItem is one schedule as it is now. It stays comparable so a changed plan is detected after the confirm.
type moveItem struct {
	Kind       string `json:"kind"`
	App        string `json:"app,omitempty"`
	Name       string `json:"name"`
	Schedule   string `json:"schedule"`
	Retain     int    `json:"retain"`
	RetainDays int    `json:"retain_days"`
	Timezone   string `json:"timezone,omitempty"`
	Paused     bool   `json:"paused"`
	SqlitePath string `json:"sqlite_path,omitempty"`
	Continuous bool   `json:"continuous,omitempty"`
	Enabled    bool   `json:"enabled"`
	Blocked    string `json:"blocked,omitempty"`
}

func (i moveItem) label() string {
	// ref: d6e865519f18
	if i.App != "" {
		return i.App + "/" + i.Name
	}
	return i.Name
}

type moveResult struct {
	moveItem
	Status   string `json:"status"`
	Error    string `json:"error,omitempty"`
	BackupID string `json:"backup_id,omitempty"`
}

type movePlan struct {
	Items  []moveItem
	ByHand []string
}

type moveReport struct {
	From     string       `json:"from"`
	To       string       `json:"to"`
	DryRun   bool         `json:"dry_run"`
	Items    []moveResult `json:"items"`
	Warnings []string     `json:"warnings"`
	ByHand   []string     `json:"change_by_hand"`
}

func runBackupTargetsMove(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "backup-targets move", "print the plan or the result per item as JSON", stderr)
	dryRun := fs.Bool("dry-run", false, "test the new target and list what would move, change nothing")
	yes := fs.Bool("yes", false, "move without asking")
	allowPlain := fs.Bool("allow-unencrypted", false, "allow moving from an encrypting target to one that does not encrypt")
	backupNow := fs.Bool("backup-now", false, "also start a first backup on the new target for each moved, unpaused schedule")
	atomic := fs.Bool("atomic", false, "let the server plan and move every schedule in one step")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, backupTargetsMoveUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	ids, ok := requireArgs(fs, stderr, prog, "backup-targets move", "the old and the new backup target id", 2)
	if !ok {
		return exitUsage
	}
	oldID, newID := ids[0], ids[1]
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if oldID == newID {
		return fail(newValidationError("the old and the new target are the same"))
	}
	if *atomic && *backupNow {
		return fail(newValidationError("--backup-now does not work with --atomic"))
	}

	ctx := context.Background()
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	from, err := client.GetBackupTarget(ctx, oldID)
	if err != nil {
		return fail(fmt.Errorf("get backup target %q: %w", oldID, err))
	}
	to, err := client.GetBackupTarget(ctx, newID)
	if err != nil {
		return fail(fmt.Errorf("get backup target %q: %w", newID, err))
	}
	if *atomic {
		return atomicMove{
			client: client, from: from, to: to, stdout: stdout, stderr: stderr, jsonOut: jsonOut, of: of,
			dryRun: *dryRun, yes: *yes, allowPlain: *allowPlain,
		}.run(ctx)
	}
	if err := client.TestBackupTarget(ctx, newID); err != nil {
		return fail(fmt.Errorf("test of new target %q failed, nothing was changed: %w", newID, err))
	}
	plan, err := buildMovePlan(ctx, client, from, to)
	if err != nil {
		return fail(fmt.Errorf("nothing was changed: %w", err))
	}

	report := moveReport{From: oldID, To: newID, DryRun: *dryRun, Items: []moveResult{}, Warnings: moveWarnings(from, to, plan), ByHand: plan.ByHand}
	for _, it := range plan.Items {
		status := "would move"
		if it.Blocked != "" {
			status = "blocked"
		}
		report.Items = append(report.Items, moveResult{moveItem: it, Status: status})
	}
	render := func() int {
		return writeResult(stdout, stderr, of, report, func() { printMoveReport(stdout, report) })
	}
	movable := slices.ContainsFunc(plan.Items, func(i moveItem) bool { return i.Blocked == "" })
	if *dryRun {
		return render()
	}

	if movable {
		if downgrade := encryptionDowngrades(from, to); len(downgrade) > 0 && !*allowPlain {
			return fail(newValidationError("%s Nothing was changed: turn encryption on for %q, or pass --allow-unencrypted", strings.Join(downgrade, " "), to.Name))
		}
		if !*yes {
			printMoveReport(stderr, report)
		}
		if err := confirmAction(os.Stdin, stderr, fmt.Sprintf("Point these schedules at %q", to.Name), *yes, "--yes"); err != nil {
			return fail(err)
		}
		again, err := buildMovePlan(ctx, client, from, to)
		if err != nil {
			return fail(fmt.Errorf("nothing was changed: %w", err))
		}
		if !slices.Equal(again.Items, plan.Items) {
			return fail(newValidationError("the schedules changed since the plan was shown, nothing was changed: run the command again"))
		}
	}

	notMoved := 0
	for i := range report.Items {
		r := &report.Items[i]
		if r.Blocked != "" {
			notMoved++
			continue
		}
		if err := moveOne(ctx, client, r.moveItem, newID, &r.Paused); err != nil {
			r.Status, r.Error = "failed", err.Error()
			notMoved++
			continue
		}
		r.Status = "moved"
		if !*backupNow || r.Paused {
			continue
		}
		id, err := startMovedBackup(ctx, client, r.moveItem, newID)
		if err != nil {
			r.Status, r.Error = "moved, first backup not started", err.Error()
			notMoved++
			continue
		}
		r.BackupID = id
	}

	if code := render(); code != exitOK {
		return code
	}
	if notMoved > 0 {
		return fail(fmt.Errorf("%d of %d schedules need attention, see the result above; running the command again is safe", notMoved, len(report.Items)))
	}
	return exitOK
}

// buildMovePlan only reads. Any failed read aborts, so a schedule is never silently left out.
func buildMovePlan(ctx context.Context, client *Client, from, to apiclient.BackupTargetResource) (movePlan, error) {
	plan := movePlan{Items: []moveItem{}, ByHand: []string{}}

	dbs, err := client.ListDatabases(ctx)
	if err != nil {
		return plan, fmt.Errorf("list databases: %w", err)
	}
	for _, d := range dbs {
		if d.BackupTargetID != from.ID || d.BackupSchedule == "" {
			continue
		}
		it := moveItem{Kind: moveKindDatabase, Name: d.Name, Schedule: d.BackupSchedule, Retain: d.BackupRetain, RetainDays: d.BackupRetainDays, Timezone: d.BackupTimezone, Enabled: true}
		if !isPlainS3(to) {
			st, err := client.GetPITRStatus(ctx, d.Name)
			if err != nil {
				return plan, fmt.Errorf("check point-in-time restore of %q: %w", d.Name, err)
			}
			if (st.Enabled || st.BaseBackupSchedule != "") && st.BaseBackupTargetID == "" {
				it.Blocked = "point-in-time restore is on and its base backups and WAL need a plain S3 target: give base backups their own S3 target first"
			}
		}
		plan.Items = append(plan.Items, it)
	}

	if err := addDatabaseByHand(ctx, client, from.ID, dbs, &plan); err != nil {
		return plan, err
	}

	coverage, err := client.BackupCoverage(ctx)
	if err != nil {
		return plan, fmt.Errorf("list volumes: %w", err)
	}
	for _, row := range coverage.Resources {
		if row.Kind != moveKindVolume {
			continue
		}
		cfg, err := client.GetVolumeBackupSchedule(ctx, row.AppName, row.Name)
		if err != nil {
			return plan, fmt.Errorf("get backup schedule of volume %s/%s: %w", row.AppName, row.Name, err)
		}
		if cfg.TargetID != from.ID || cfg.Schedule == "" {
			continue
		}
		plan.Items = append(plan.Items, moveItem{
			Kind: moveKindVolume, App: row.AppName, Name: row.Name, Schedule: cfg.Schedule, Retain: cfg.Retain, RetainDays: cfg.RetainDays,
			Paused: cfg.Paused, SqlitePath: cfg.SqlitePath, Continuous: cfg.Continuous, Enabled: true,
		})
	}

	if err := addComposeItems(ctx, client, from.ID, &plan); err != nil {
		return plan, err
	}
	if err := blockUnsafeRetention(ctx, client, from, to, plan.Items); err != nil {
		return plan, err
	}
	return plan, nil
}

// isPlainS3 is true for targets that base backups and WAL can reach.
func isPlainS3(t apiclient.BackupTargetResource) bool {
	switch t.Provider {
	case "aws", "r2", "custom":
		return !strings.HasPrefix(t.Endpoint, "agent://")
	}
	return false
}

// addDatabaseByHand lists targets set apart from the dump schedule, which this command leaves alone.
func addDatabaseByHand(ctx context.Context, client *Client, fromID string, dbs []apiclient.DatabaseResource, plan *movePlan) error {
	type handRead struct {
		baseTarget, oplogTarget string
		err                     error
	}
	reads := parallelMap(dbs, func(d apiclient.DatabaseResource) (r handRead) {
		st, err := client.GetPITRStatus(ctx, d.Name)
		if err != nil {
			r.err = fmt.Errorf("check base backup target of %q: %w", d.Name, err)
			return r
		}
		r.baseTarget = st.BaseBackupTargetID
		oplog, err := client.GetOplogCapture(ctx, d.Name)
		if err != nil {
			r.err = fmt.Errorf("check oplog capture of %q: %w", d.Name, err)
			return r
		}
		r.oplogTarget = oplog.TargetID
		return r
	})
	for i, d := range dbs {
		// Any failed read aborts, so the partial plan is never used.
		if reads[i].err != nil {
			return reads[i].err
		}
		if reads[i].baseTarget == fromID {
			plan.ByHand = append(plan.ByHand, "base backups of database "+d.Name)
		}
		if reads[i].oplogTarget == fromID {
			plan.ByHand = append(plan.ByHand, "oplog capture of database "+d.Name)
		}
	}
	return nil
}

func addComposeItems(ctx context.Context, client *Client, fromID string, plan *movePlan) error {
	apps, err := client.ListApps(ctx)
	if err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	stacks, err := client.ListComposeStacks(ctx)
	if err != nil && !moveStatusIs(err, http.StatusNotImplemented) {
		return fmt.Errorf("list compose stacks: %w", err)
	}
	var names []string
	for _, a := range apps {
		names = append(names, a.Name)
		if a.StorageTargetID == fromID {
			plan.ByHand = append(plan.ByHand, "app storage of "+a.Name)
		}
	}
	for _, s := range stacks {
		names = append(names, s.AppID)
	}
	slices.Sort(names)
	type serviceRead struct {
		services []apiclient.ComposeDBServiceResource
		err      error
	}
	unique := slices.Compact(names)
	reads := parallelMap(unique, func(app string) (r serviceRead) {
		r.services, r.err = client.ListComposeDBServices(ctx, app)
		return r
	})
	for i, app := range unique {
		services, err := reads[i].services, reads[i].err
		if moveStatusIs(err, http.StatusNotFound) {
			continue
		}
		if moveStatusIs(err, http.StatusNotImplemented) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("list database services of %q: %w", app, err)
		}
		for _, s := range services {
			if s.TargetID != fromID || s.Schedule == "" {
				continue
			}
			plan.Items = append(plan.Items, moveItem{
				Kind: moveKindCompose, App: app, Name: s.Service, Schedule: s.Schedule, Retain: s.Retain, RetainDays: s.RetainDays,
				Paused: s.Paused, Enabled: s.Enabled,
			})
		}
	}
	return nil
}

// blockUnsafeRetention blocks schedules whose retention would resolve differently after the move.
func blockUnsafeRetention(ctx context.Context, client *Client, from, to apiclient.BackupTargetResource, items []moveItem) error {
	if !slices.ContainsFunc(items, func(i moveItem) bool { return i.Retain == 0 }) {
		return nil
	}
	setting, err := client.GetRuntimeSetting(ctx, moveRetainDefaultKey)
	if err != nil {
		return fmt.Errorf("read the %s setting: %w", moveRetainDefaultKey, err)
	}
	def := fmt.Sprint(setting.Value)
	for i := range items {
		switch {
		case items[i].Blocked != "" || items[i].Retain != 0:
		case def != "0":
			items[i].Blocked = "has no retain count, and saving it again would apply " + moveRetainDefaultKey + "=" + def + ": set retention first"
		case items[i].RetainDays == 0 && (from.Provider == "local") != (to.Provider == "local"):
			items[i].Blocked = "has no retention of its own, and local and other targets apply different defaults: set a retain count or days first"
		}
	}
	return nil
}

func moveStatusIs(err error, status int) bool {
	var apiErr *apiclient.APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == status
}

// moveOne saves the same schedule against the new target and checks what the server stored.
func moveOne(ctx context.Context, client *Client, it moveItem, newID string, paused *bool) error {
	var targetID string
	var retain, days int
	var nowPaused bool
	switch it.Kind {
	case moveKindDatabase:
		got, err := client.SetBackupSchedule(ctx, it.Name, apiclient.SetBackupScheduleRequest{TargetID: newID, Schedule: it.Schedule, Retain: it.Retain, RetainDays: it.RetainDays, Timezone: it.Timezone})
		if err != nil {
			return err
		}
		targetID, retain, days, nowPaused = got.TargetID, got.Retain, got.RetainDays, got.Paused
	case moveKindVolume:
		// Continuous is left out so the server keeps it.
		got, err := client.SetVolumeBackupSchedule(ctx, it.App, it.Name, apiclient.SetVolumeBackupScheduleRequest{TargetID: newID, Schedule: it.Schedule, Retain: it.Retain, RetainDays: it.RetainDays, SqlitePath: it.SqlitePath})
		if err != nil {
			return err
		}
		targetID, retain, days, nowPaused = got.TargetID, got.Retain, got.RetainDays, got.Paused
		if got.SqlitePath != it.SqlitePath || got.Continuous != it.Continuous {
			return errors.New("moved, but the SQLite settings changed: check this volume")
		}
	default:
		enabled := it.Enabled
		got, err := client.SetComposeDBBackupSchedule(ctx, it.App, it.Name, apiclient.SetComposeDBBackupScheduleRequest{TargetID: newID, Schedule: it.Schedule, Retain: it.Retain, RetainDays: it.RetainDays, Enabled: &enabled})
		if err != nil {
			return err
		}
		targetID, retain, days, nowPaused = got.TargetID, got.Retain, got.RetainDays, got.Paused
	}
	*paused = nowPaused
	switch {
	case targetID != newID:
		return fmt.Errorf("the server still reports target %q", targetID)
	case retain != it.Retain || days != it.RetainDays:
		return fmt.Errorf("moved, but retention is now %d backups and %d days: check this schedule", retain, days)
	case it.Paused && !nowPaused:
		return errors.New("moved, but the schedule is no longer paused: pause it again")
	}
	return nil
}

func startMovedBackup(ctx context.Context, client *Client, it moveItem, targetID string) (string, error) {
	switch it.Kind {
	case moveKindDatabase:
		h, err := client.TriggerBackup(ctx, it.Name, targetID)
		return h.ID, err
	case moveKindVolume:
		h, err := client.TriggerVolumeBackup(ctx, it.App, it.Name, targetID)
		return h.ID, err
	default:
		run, err := client.TriggerComposeDBBackup(ctx, it.App, it.Name, targetID)
		return run.ID, err
	}
}

func moveWarnings(from, to apiclient.BackupTargetResource, plan movePlan) []string {
	out := []string{
		"Old backups stay on the old target and are not copied. Each schedule's retention still ages them out as before. Keep the old target.",
		"Only schedules your token can see are listed.",
	}
	out = append(out, encryptionDowngrades(from, to)...)
	if slices.ContainsFunc(plan.Items, func(i moveItem) bool { return i.Kind == moveKindDatabase }) {
		out = append(out, "Base backups without their own target follow the database schedule to the new target.")
	}
	return out
}

func encryptionDowngrades(from, to apiclient.BackupTargetResource) []string {
	var out []string
	if from.EncryptDumps && !to.EncryptDumps {
		out = append(out, "The old target encrypts database dumps and the new one does not.")
	}
	if from.IncrementalVolumes && !to.IncrementalVolumes {
		out = append(out, "The old target stores volumes encrypted and deduplicated and the new one does not.")
	}
	return out
}

func printMoveReport(w io.Writer, r moveReport) {
	_, _ = fmt.Fprintf(w, "Move backup schedules from %s to %s\n", r.From, r.To)
	if len(r.Items) == 0 {
		_, _ = fmt.Fprintln(w, "no database, volume or compose database schedule uses the old target")
	}
	for _, it := range r.Items {
		extra := []string{fmt.Sprintf("cron %q", it.Schedule), fmt.Sprintf("retain %d", it.Retain), fmt.Sprintf("retain days %d", it.RetainDays)}
		if it.Paused {
			extra = append(extra, "paused")
		}
		if !it.Enabled {
			extra = append(extra, "disabled")
		}
		if it.SqlitePath != "" {
			extra = append(extra, "sqlite "+it.SqlitePath)
		}
		if it.Continuous {
			extra = append(extra, "continuous")
		}
		_, _ = fmt.Fprintf(w, "  %s: %s %s (%s)\n", it.Status, it.Kind, it.label(), strings.Join(extra, ", "))
		for _, note := range []string{it.Blocked, it.Error} {
			if note != "" {
				_, _ = fmt.Fprintf(w, "    %s\n", note)
			}
		}
		if it.BackupID != "" {
			_, _ = fmt.Fprintf(w, "    backup %s started, not yet finished\n", it.BackupID)
		}
	}
	for _, warning := range r.Warnings {
		_, _ = fmt.Fprintf(w, "note: %s\n", warning)
	}
	for _, h := range r.ByHand {
		_, _ = fmt.Fprintf(w, "change by hand: %s\n", h)
	}
	_, _ = fmt.Fprintln(w, "not moved by this command, check them yourself: backup copies, control plane backups and standby, log archive, build cache, storage buckets, predeploy snapshots and storage defaults")
}

func backupTargetsMoveUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s backup-targets move <old> <new> [--dry-run] [--yes] [--backup-now] [--allow-unencrypted] [--atomic] [flags]

Tests the new target, then points every database, app volume and compose
database schedule that uses the old target at the new one, keeping cron,
retention, paused state and SQLite settings. Old backups stay on the old target:
nothing is copied or deleted. Exits non-zero if any schedule was not moved.

Flags:
  --dry-run                test the new target and list what would move, change nothing
  --yes                    move without asking
  --allow-unencrypted      move even though the new target does not encrypt and the old one does
  --backup-now             also start a first backup on the new target for each moved, unpaused schedule
  --atomic                 the server moves every schedule in one step and lists what stays; not with --backup-now
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the result per item as JSON
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL)
}
