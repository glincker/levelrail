package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runUpgrade implements "upgrade": run the read-only preflight, take a control
// plane backup, and print the command that performs the upgrade. It never
// upgrades by itself.
func runUpgrade(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if code, handled := runUpgradeSubcommand(prog, args, stdout, stderr, lookupEnv); handled {
		return code
	}
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "upgrade", "print the preflight as JSON to stdout and nothing else", stderr)
	noBackup := fs.Bool("no-backup", false, "do not take the control plane backup at all")
	skipBackup := fs.Bool("skip-backup", false, "do not stop when the control plane backup fails or the disk is short; with --apply the upgrade then has no database restore point")
	now := fs.Bool("now", false, "bypass the release cache and look up the newest release now")
	list := fs.Bool("list", false, "list the last 5 releases with a schema compatibility verdict")
	channel := fs.String("channel", "", "with --list: stable, beta or all (default: the configured channel)")
	planVersion := fs.String("rollback-plan", "", "preview a rollback to `version` (read-only; applying happens on the host)")
	rollbackTo := fs.String("rollback", "", "roll the control plane back to retained release `version` (binary only, needs --yes)")
	yes := fs.Bool("yes", false, "with --rollback or --free-space: confirm without a prompt")
	freeSpace := fs.Bool("free-space", false, "with --apply: when the disk is short, show the unused images and build cache, remove them after confirmation, then upgrade if there is room (volumes and containers are never touched)")
	history := fs.Bool("history", false, "list recorded control plane upgrades, rollbacks and installs (add --json for JSON)")
	ack := fs.String("ack", "", "acknowledge the recorded upgrade `id`")
	apply := fs.Bool("apply", false, "download, verify, back up, swap and health-check the new release, rolling back automatically on failure")
	applyTo := fs.String("version", "", "with --apply or --plan: release `tag` to install (default: latest on the channel)")
	applyAck := fs.String("ack-breaking", "", "with --apply: comma-separated breaking-change `ids` you acknowledge")
	planOnly := fs.Bool("plan", false, "show the breaking changes between the running version and the target, change nothing")
	dryRun := fs.Bool("dry-run", false, "same as --plan: show target schema, migration count and rollback commands, change nothing")
	migrateCheck := fs.Bool("migrate-check", false, "try the running binary's pending migrations on a copy of the database and report; the live database is not touched")
	attempts := fs.Bool("attempts", false, "list recorded self-upgrade attempts with their step timelines")
	check := fs.Bool("check", false, "read-only readiness verdict: ordered blockers with the command for each and a go or no go line (exit 1 on no go); takes no backup")
	whenIdle := fs.Bool("when-idle", false, "upgrade as soon as no restore, copy, backup, import or move is running; the server waits, so the command returns at once")
	anyway := fs.Bool("anyway", false, "with --apply: upgrade even though running work is cut off, after listing it")
	noWatch := fs.Bool("no-wait", false, "with --apply: return once the upgrade has started instead of following it")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s upgrade [flags]\n\nChecks the running version against the latest release, runs the preflight\n(release signature, Docker Engine, free disk, backup), takes a control plane\nbackup, and prints the command that upgrades. It never upgrades by itself.\n\n--history shows every recorded upgrade and --ack <id> acknowledges one;\n--plan (or --dry-run) shows breaking changes and the rollback commands and --apply upgrades with automatic rollback;\n--apply --free-space cleans up unused images and build cache first when the disk is short;\n--when-idle upgrades once running work is done and --apply --anyway cuts it off;\n--attempts lists self-upgrade runs; --migrate-check tries the pending migrations on a copy of the database; --rollback <version> --yes returns to a retained release (binary only); --list shows recent releases; --rollback-plan <version> previews returning to\none. The upgrade is refused when its backup fails or the disk is short unless you pass --skip-backup. Subcommands: schedule (--at TIME | --window, show, cancel), auto (get, set) and backup-now. A rollback that needs a backup restore is applied on the host with `sudo <control plane binary> rollback`.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()

	if *freeSpace && (*skipBackup || !*apply) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--free-space works with --apply and not with --skip-backup"))
	}
	if *rollbackTo != "" {
		return runUpgradeRollback(ctx, client, *rollbackTo, *yes, jsonOut, of, stdout, stderr)
	}
	if *migrateCheck {
		return runUpgradeMigrateCheck(ctx, client, jsonOut, of, stdout, stderr)
	}
	if *whenIdle && (*anyway || *skipBackup) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--when-idle does not work with --anyway or --skip-backup"))
	}
	if *apply || *planOnly || *dryRun || *whenIdle || *anyway {
		return runUpgradeApply(ctx, client, upgradeApplyOptions{target: *applyTo, ack: *applyAck, plan: *dryRun || (*planOnly && !*apply), watch: !*noWatch, skipBackup: *skipBackup, freeSpace: *freeSpace, yes: *yes, whenIdle: *whenIdle, anyway: *anyway, prog: prog}, jsonOut, of, stdout, stderr)
	}
	if *attempts {
		return runUpgradeAttempts(ctx, client, jsonOut, of, stdout, stderr)
	}
	if *history {
		return runUpgradeHistory(ctx, client, jsonOut, of, stdout, stderr)
	}
	if *ack != "" {
		return runUpgradeAck(ctx, client, *ack, jsonOut, of, stdout, stderr)
	}
	if *list {
		return runUpgradeList(ctx, client, *channel, jsonOut, of, stdout, stderr)
	}
	if *planVersion != "" {
		return runUpgradeRollbackPlan(ctx, client, *planVersion, jsonOut, of, stdout, stderr)
	}

	preflight := client.GetUpdatePreflight
	if *now {
		preflight = client.RecheckUpdatePreflight
	}
	pre, err := preflight(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade preflight: %w", err))
	}
	if *check {
		if err := renderResult(stdout, of.Format, of.Query, pre, func() { printUpgradeVerdict(stdout, pre) }); err != nil {
			_, _ = fmt.Fprintln(stderr, err)
			return exitCodeForError(err)
		}
		if pre.Verdict == "no_go" {
			return exitCheckFailed
		}
		return exitOK
	}
	backupNote := "skipped (--no-backup)"
	backupFailed := false
	if !*noBackup && !pre.Blocked {
		if b, err := client.CreateControlPlaneBackup(ctx); err != nil {
			backupNote = "failed: " + err.Error()
			backupFailed = !*skipBackup
		} else {
			backupNote = "taken: " + b.Name + "; restore with: sudo systemctl stop levelrail && sudo levelrail restore-db <data dir>/control-plane-backups/" + b.Name
		}
	} else if pre.Blocked {
		backupNote = "skipped (preflight blocked)"
	}
	if err := renderResult(stdout, of.Format, of.Query, pre, func() { printUpgradeHuman(stdout, pre, backupNote) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if backupFailed {
		_, _ = fmt.Fprintln(stderr, "upgrade stopped: the control plane backup failed. Fix that, or pass --skip-backup to go on without a restore point.")
		return exitCheckFailed
	}
	if pre.Blocked {
		return exitCheckFailed
	}
	return exitOK
}

func printUpgradeVerdict(out io.Writer, p updatePreflight) {
	for i, b := range p.Blockers {
		_, _ = fmt.Fprintf(out, "%d. %s: %s\n   run: %s\n", i+1, b.Name, b.Message, b.Command)
	}
	_, _ = fmt.Fprintln(out, p.VerdictLine)
}

func printUpgradeHuman(out io.Writer, p updatePreflight, backupNote string) {
	_, _ = fmt.Fprintf(out, "running version:  %s\n", p.CurrentVersion)
	if p.LatestVersion == nil {
		_, _ = fmt.Fprintln(out, "latest release:   unknown")
	} else {
		_, _ = fmt.Fprintf(out, "latest release:   %s\n", *p.LatestVersion)
	}
	if p.State != "" {
		_, _ = fmt.Fprintf(out, "state:           %s\n", p.State)
		_, _ = fmt.Fprintf(out, "reason:          %s\n", p.StateReason)
	}
	for i, b := range p.Blockers {
		_, _ = fmt.Fprintf(out, "blocker %d: %s: %s\n      run: %s\n", i+1, b.Name, b.Message, b.Command)
	}
	if p.VerdictLine != "" {
		_, _ = fmt.Fprintf(out, "verdict: %s\n", p.VerdictLine)
	}
	for _, c := range p.Checks {
		_, _ = fmt.Fprintf(out, "[%s] %s: %s\n", c.Status, c.Name, c.Message)
		if c.Status == "ok" || c.Status == "unknown" {
			continue
		}
		if c.Hint != "" {
			_, _ = fmt.Fprintf(out, "      %s\n", c.Hint)
		}
		if c.Fix != nil && c.Fix.Action == "backup_now" {
			_, _ = fmt.Fprintln(out, "      fix: run the upgrade backup-now subcommand")
		}
		if c.Fix != nil && c.Fix.Action == "open_rollback" {
			_, _ = fmt.Fprintln(out, "      fix: `upgrade --list` shows the releases your database supports, `upgrade --rollback-plan <version>` previews going back")
		}
	}
	_, _ = fmt.Fprintf(out, "control plane backup: %s\n", backupNote)
	switch {
	case heldByRunningWork(p):
		_, _ = fmt.Fprintln(out, "\nHeld back by running work. Use --when-idle to upgrade when it is done, or --apply --anyway to cut it off. Fix any other failing check first.")
	case p.State == "ahead_of_releases":
		_, _ = fmt.Fprintln(out, "\nNothing to upgrade to: your data is newer than the latest release. The next release that includes your data format is offered automatically.")
	case p.Waiting:
		_, _ = fmt.Fprintln(out, "\nNot ready yet: the release is still being published. Re-check in a few minutes.")
	case p.Blocked:
		_, _ = fmt.Fprintln(out, "\nUpgrade blocked: fix the failing checks above first.")
	case !p.UpdateAvailable:
		_, _ = fmt.Fprintln(out, "\nAlready up to date.")
	case p.Edge != nil:
		printEdgeGuidance(out, p.Edge)
	default:
		_, _ = fmt.Fprintf(out, "\nUpgrade with:\n  %s\n\nRoll back with:\n  %s\n", p.UpgradeCommand, p.RollbackCommand)
	}
}

func printEdgeGuidance(out io.Writer, g *apiclient.EdgeGuidance) {
	_, _ = fmt.Fprintf(out, "\nThe edge channel follows a container image (%s), not a signed release binary.\n", g.Image)
	if g.Installable {
		_, _ = fmt.Fprintf(out, "Pull and recreate the container:\n  %s\n  %s\n", g.PullCommand, g.RecreateCommand)
		return
	}
	_, _ = fmt.Fprintln(out, "This install runs as a host binary, so edge cannot be installed here.")
	_, _ = fmt.Fprintln(out, "Switch the channel under Settings > Updates, or with `settings updates set --channel beta` (or stable).")
}

func runUpgradeRollback(ctx context.Context, client *Client, version string, yes, jsonOut bool, of outputFlags, stdout, stderr io.Writer) int {
	plan, err := client.GetRollbackPlan(ctx, version)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("rollback plan: %w", err))
	}
	if !plan.OneClick {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("this rollback cannot be applied remotely: %s. Run on the host: %s", plan.OneClickReason, plan.Command))
	}
	if !yes {
		return reportError(stdout, stderr, jsonOut, newValidationError("rolling back %s to %s restarts the control plane (about %ds); repeat with --yes to confirm", plan.CurrentVersion, version, plan.DowntimeSeconds))
	}
	started, err := client.StartRollback(ctx, version)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("start rollback: %w", err))
	}
	if err := renderResult(stdout, of.Format, of.Query, started, func() {
		_, _ = fmt.Fprintf(stdout, "rollback to %s started on the host; the control plane restarts shortly\n", started.TargetVersion)
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}
