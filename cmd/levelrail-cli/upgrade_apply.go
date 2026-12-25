package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	upgradeWatchInterval = 3 * time.Second
	upgradeWatchTimeout  = 10 * time.Minute
)

type upgradeApplyOptions struct {
	target string
	ack    string
	plan   bool
	watch  bool
	// skipBackup upgrades even when the disk check or the backup would refuse.
	skipBackup bool
	// freeSpace cleans up unused images and build cache when the disk is short.
	freeSpace bool
	yes       bool
	// whenIdle waits for running work; anyway cuts it off.
	whenIdle bool
	anyway   bool
	prog     string
}

// Refuses to upgrade until the flagged breaking changes are acknowledged.
func runUpgradeApply(ctx context.Context, client *Client, opts upgradeApplyOptions, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	plan, err := client.GetSelfUpgradePlan(ctx, opts.target)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade plan: %w", err))
	}
	if opts.plan {
		if opts.freeSpace && plan.Disk.Known && !plan.Disk.OK {
			if _, err := previewFreeSpace(ctx, client, plan, stderr); err != nil {
				return reportError(stdout, stderr, jsonOut, err)
			}
		}
		if err := renderResult(stdout, of.Format, of.Query, plan, func() { printUpgradePlan(stdout, plan) }); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	if !jsonOut {
		printUpgradePlan(stdout, plan)
	}
	if !plan.CanApply {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("this host cannot apply the upgrade from the API: %s. Run on the host: %s", plan.CannotApplyWhy, plan.Command))
	}
	acked := splitCSV(opts.ack)
	if missing := unackedBreaking(plan.Breaking, acked); len(missing) > 0 {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("breaking changes need acknowledgement: re-run with --ack-breaking %s", strings.Join(missing, ",")))
	}
	if plan.Disk.Known && !plan.Disk.OK && !opts.skipBackup {
		if !opts.freeSpace {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("not enough free disk for the backup and the new release (%d MiB free, about %d MiB needed). Run `%s upgrade --apply --free-space` to remove unused images and build cache first, or pass --skip-backup to upgrade without a database restore point", plan.Disk.FreeBytes>>20, plan.Disk.RequiredBytes>>20, opts.prog))
		}
		out := stdout
		if jsonOut {
			out = stderr
		}
		plan, err = freeSpaceForUpgrade(ctx, client, plan, opts, out, stderr)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		// The new plan is what gets applied, so its acknowledgements must hold too.
		if missing := unackedBreaking(plan.Breaking, acked); len(missing) > 0 {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("breaking changes need acknowledgement: re-run with --ack-breaking %s", strings.Join(missing, ",")))
		}
	}
	if opts.whenIdle {
		return startWhenIdle(ctx, client, plan.TargetVersion, acked, jsonOut, of, stdout, stderr)
	}
	// An older server has no list; its own start route still decides.
	running, _ := client.GetRunningWork(ctx)
	if len(running.Keys) > 0 {
		printRunningWork(stderr, running)
		if !opts.anyway {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("work is running that the restart would end. Run `%s upgrade --when-idle` to upgrade when it is done, or `%s upgrade --apply --anyway` to cut it off", opts.prog, opts.prog))
		}
	}
	before := map[string]bool{}
	if prior, lerr := client.ListSelfUpgradeAttempts(ctx); lerr == nil {
		for _, a := range prior.Attempts {
			before[a.ID] = true
		}
	}
	var base upgradeBaseline
	if opts.watch {
		base = captureUpgradeBaseline(ctx, client)
	}
	start := client.StartSelfUpgrade
	if opts.anyway {
		start = func(ctx context.Context, target string, ack []string, skipBackup bool) (apiclient.SelfUpgradeStarted, error) {
			return client.StartSelfUpgradeAnyway(ctx, target, ack, skipBackup, running.Keys)
		}
	}
	if _, err := start(ctx, plan.TargetVersion, acked, opts.skipBackup); err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start upgrade: %w", err))
	}
	if !opts.watch {
		if err := renderResult(stdout, of.Format, of.Query, map[string]string{"status": "started", "target_version": plan.TargetVersion}, func() {
			_, _ = fmt.Fprintf(stdout, "upgrade to %s started on the host\n", plan.TargetVersion)
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		return exitOK
	}
	return watchUpgrade(ctx, client, plan.TargetVersion, before, base, opts.prog, jsonOut, of, stdout, stderr)
}

// upgradeResult is the attempt with the post-upgrade check added to it.
type upgradeResult struct {
	apiclient.SelfUpgradeAttempt
	PostUpgrade *upgradeAfter `json:"post_upgrade,omitempty"`
}

// watchUpgrade follows the run this command started (attempts that existed
// before the start are ignored) and prints each live log line once. A
// successful run is followed by the check of what stopped working.
func watchUpgrade(ctx context.Context, client *Client, target string, before map[string]bool, base upgradeBaseline, prog string, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	deadline := time.Now().Add(upgradeWatchTimeout)
	printed := 0
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return reportError(stdout, stderr, jsonOut, ctx.Err())
		case <-time.After(upgradeWatchInterval):
		}
		// The control plane restarts mid-upgrade, so errors here are normal.
		list, err := client.ListSelfUpgradeAttempts(ctx)
		if err != nil {
			continue
		}
		var last *apiclient.SelfUpgradeAttempt
		for i := range list.Attempts {
			if list.Attempts[i].ToVersion == target && !before[list.Attempts[i].ID] {
				last = &list.Attempts[i]
				break
			}
		}
		if last == nil {
			continue
		}
		if !jsonOut {
			for ; printed < len(last.Log); printed++ {
				l := last.Log[printed]
				_, _ = fmt.Fprintf(stderr, "%s  %-16s %s\n", l.At, l.Step, l.Line)
			}
		}
		if last.Outcome == "running" {
			continue
		}
		result := upgradeResult{SelfUpgradeAttempt: *last}
		if last.Outcome == "succeeded" {
			_, _ = fmt.Fprintln(stderr, "checking apps, domains, certificates and backups")
			after := checkAfterUpgrade(ctx, client, base, prog)
			result.PostUpgrade = &after
		}
		if err := renderResult(stdout, of.Format, of.Query, result, func() {
			printUpgradeAttempt(stdout, *last)
			if result.PostUpgrade != nil {
				printUpgradeAfter(stdout, *result.PostUpgrade)
			}
		}); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		if result.PostUpgrade != nil && result.PostUpgrade.OK {
			return exitOK
		}
		return exitCheckFailed
	}
	return reportError(stdout, stderr, jsonOut, errors.New("timed out waiting for the upgrade to finish; check upgrade --attempts"))
}

func runUpgradeAttempts(ctx context.Context, client *Client, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	list, err := client.ListSelfUpgradeAttempts(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade attempts: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, list, func() {
		if len(list.Attempts) == 0 {
			_, _ = fmt.Fprintln(stdout, "no self-upgrade attempts recorded")
		}
		for _, a := range list.Attempts {
			printUpgradeAttempt(stdout, a)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printUpgradePlan(out io.Writer, p apiclient.SelfUpgradePlan) {
	_, _ = fmt.Fprintf(out, "upgrade %s -> %s\n", p.CurrentVersion, p.TargetVersion)
	if !p.NotesAvailable {
		_, _ = fmt.Fprintln(out, "release notes could not be fetched, breaking changes are unknown")
	}
	for _, b := range p.Breaking {
		mark := "info"
		if b.RequiresAck {
			mark = "ACK REQUIRED"
		}
		_, _ = fmt.Fprintf(out, "breaking [%s] %s (%s): %s\n", mark, b.ID, b.Version, b.Summary)
	}
	if len(p.Breaking) == 0 && p.NotesAvailable {
		_, _ = fmt.Fprintln(out, "no breaking changes declared")
	}
	if p.DBSchemaVersion != nil && p.TargetSchemaVersion != nil {
		_, _ = fmt.Fprintf(out, "database schema %d -> %d", *p.DBSchemaVersion, *p.TargetSchemaVersion)
		if p.PendingMigrations != nil {
			_, _ = fmt.Fprintf(out, " (%d migrations will run)", *p.PendingMigrations)
		}
		_, _ = fmt.Fprintln(out)
	}
	printPendingMigrations(out, p)
	_, _ = fmt.Fprintf(out, "steps: %s (automatic rollback if the new release is not healthy)\n", strings.Join(p.Steps, ", "))
	printUpgradeHostPlan(out, p)
	if len(p.RollbackCommands) > 0 {
		_, _ = fmt.Fprintf(out, "to roll back:\n  %s\n", strings.Join(p.RollbackCommands, "\n  "))
	}
}

func printUpgradeAttempt(out io.Writer, a apiclient.SelfUpgradeAttempt) {
	_, _ = fmt.Fprintf(out, "%s  %-11s %s -> %s  by %s  %s\n", a.StartedAt, a.Outcome, a.FromVersion, a.ToVersion, a.Initiator, a.ID)
	for _, s := range a.Steps {
		_, _ = fmt.Fprintf(out, "    [%s] %s %s\n", s.Status, s.Name, s.Detail)
	}
	if a.Error != "" {
		_, _ = fmt.Fprintf(out, "    error: %s\n", a.Error)
	}
	if a.DatabaseRestored {
		_, _ = fmt.Fprintf(out, "    database restored: %d minutes of changes were rolled back\n", a.RolledBackMinutes)
	}
}

func unackedBreaking(breaking []apiclient.SelfUpgradeBreaking, acked []string) []string {
	have := map[string]bool{}
	for _, id := range acked {
		have[id] = true
	}
	var out []string
	for _, b := range breaking {
		if b.RequiresAck && !have[b.ID] {
			out = append(out, b.ID)
		}
	}
	return out
}

// printUpgradeHostPlan reports what the upgrade touches on the host: disk,
// the backup it takes first, the restart it causes and how to restore.
func printUpgradeHostPlan(out io.Writer, p apiclient.SelfUpgradePlan) {
	if p.Disk.Known {
		verdict := "enough"
		if !p.Disk.OK {
			verdict = "NOT ENOUGH"
		}
		_, _ = fmt.Fprintf(out, "disk: %d MiB free, about %d MiB needed for the backup, restore point and new binary (%s)\n", p.Disk.FreeBytes>>20, p.Disk.RequiredBytes>>20, verdict)
	}
	_, _ = fmt.Fprintln(out, "a control plane backup is taken before the swap; the upgrade is refused if it fails (override: --skip-backup)")
	if p.Backup.VerifyRestore {
		_, _ = fmt.Fprintln(out, "the backup is restored to a scratch copy and checked before the swap (setting upgrade.verify_backup)")
	}
	if p.Restart != "" {
		_, _ = fmt.Fprintf(out, "restart: %s (about %ds)\n", p.Restart, p.DowntimeSeconds)
	}
	if p.Backup.RestoreCommand != "" {
		_, _ = fmt.Fprintf(out, "restore the backup with (NAME is the backup file the upgrade reports):\n  %s\n", p.Backup.RestoreCommand)
	}
}

// printPendingMigrations lists the migrations the upgrade runs, by number and name.
func printPendingMigrations(out io.Writer, p apiclient.SelfUpgradePlan) {
	if len(p.PendingMigrationList) == 0 {
		return
	}
	_, _ = fmt.Fprintln(out, "pending migrations:")
	for _, m := range p.PendingMigrationList {
		_, _ = fmt.Fprintf(out, "  %04d %s\n", m.Version, m.Name)
	}
	if p.PendingMigrationSource == "running_binary" {
		_, _ = fmt.Fprintln(out, "  (listed from the running binary's embedded migrations, not the release)")
	}
	if p.PendingMigrationNote != "" {
		_, _ = fmt.Fprintf(out, "  note: %s\n", p.PendingMigrationNote)
	}
}
