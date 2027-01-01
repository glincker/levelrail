package main

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// Vars so tests can stand in for a terminal.
var (
	terminalCanAnswer = func() bool { return !ciMode && composeRestoreIsTTY(stdinSource) }
	askApply          = confirmAction
)

// humanOutput is false when the caller asked for machine readable output.
func humanOutput(fs *flag.FlagSet) bool {
	value := func(name string) string {
		if fl := fs.Lookup(name); fl != nil {
			return fl.Value.String()
		}
		return ""
	}
	format := value("output")
	return value("json") != "true" && value("query") == "" && (format == "" || format == "table")
}

// askOrRefuse asks on a terminal, otherwise returns refusal unchanged.
func askOrRefuse(ask bool, stderr io.Writer, question string, refusal error) error {
	if !ask || !terminalCanAnswer() {
		return refusal
	}
	return askApply(stdinSource, stderr, question, false, "--yes")
}

func oneStepRisk(risk string) bool { return risk == "safe" || risk == attention.RiskDeletes }

// diskCheckID is the doctor check behind the data directory disk item.
const diskCheckID = "disk_space"

// swapCheckCode is the doctor check behind the swap fix.
const swapCheckCode = "host_swap"

type attentionFixFlags struct {
	dryRun, yes bool
	// ask allows a y/N prompt in place of the --yes refusal.
	ask    bool
	target string
	// tokenFile holds a new log drain credential; empty prompts on a terminal.
	tokenFile string
	// noDelete is set by --all: a fix that deletes data needs its own id.
	noDelete bool
	// expect is what the shown plan said for this item; a run that differs is refused.
	expect string
}

func checkPlanned(expect, now string) error {
	if expect != "" && expect != now {
		return newValidationError("this changed since the plan was shown, nothing was run for it: now %s", now)
	}
	return nil
}

func runAttentionFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 247aa30d5279
	if wantsFixAll(args) {
		return runAttentionFixAll(prog, args, stdout, stderr, lookupEnv)
	}
	return runAPICmd(prog, attentionFixCommand(prog, stderr), args, stdout, stderr, lookupEnv)
}

func attentionFixCommand(prog string, stderr io.Writer) apiCmd {
	var f attentionFixFlags
	var flags *flag.FlagSet
	return apiCmd{
		label: "attention fix",
		usage: attentionUsage,
		args:  1,
		setup: func(fs *flag.FlagSet) {
			flags = fs
			fs.BoolVar(&f.dryRun, "dry-run", false, "show what would happen and change nothing")
			fs.BoolVar(&f.yes, "yes", false, "confirm a fix that deletes, restarts or replaces something")
			fs.StringVar(&f.target, "target", "", "backup target id (default: the only configured target)")
			fs.StringVar(&f.tokenFile, "token-file", "", "file with the new log drain credential, - for stdin (default: hidden prompt)")
		},
		run: func(ctx context.Context, c *Client, args []string) (any, func(io.Writer), error) {
			f.ask = humanOutput(flags)
			items, err := attention.Collect(ctx, c)
			if err != nil {
				return nil, nil, err
			}
			for _, it := range items {
				if it.ID == args[0] {
					return attentionFixItem(ctx, c, prog, stderr, it, f)
				}
			}
			return nil, nil, newValidationError("%q is not in the attention list, run \"%s attention --json\" for current ids", args[0], prog)
		},
	}
}

func attentionFixItem(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	switch it.Kind {
	case "deploy":
		return attentionRetry(ctx, c, prog, stderr, it, f)
	case attention.KindBackupOverdue:
		return attentionBackup(ctx, c, prog, stderr, it, f)
	case attention.KindRestoreDrillFailed:
		return attentionDrill(ctx, c, prog, stderr, it, f)
	case attention.KindScheduledTaskFailing:
		return attentionRunTask(ctx, c, prog, stderr, it, f)
	case "doctor":
		return attentionDoctorFix(ctx, c, prog, stderr, it, it.Params["code"], f)
	case "disk":
		return attentionDoctorFix(ctx, c, prog, stderr, it, diskCheckID, f)
	case attention.KindHostPressure:
		if it.Params["no_swap"] == "true" {
			return attentionDoctorFix(ctx, c, prog, stderr, it, swapCheckCode, f)
		}
	case attention.KindLogBudgetNear:
		return attentionRaiseLogBudget(ctx, c, prog, stderr, it, f)
	case attention.KindLogDrainMissed:
		return attentionResendLogs(ctx, c, prog, stderr, it, f)
	case kindLogDrainFailing:
		return attentionReplaceDrainToken(ctx, c, prog, stderr, it, f)
	case attention.KindMaintenanceLong:
		return attentionEndMaintenance(ctx, c, prog, stderr, it, f)
	case attention.KindBaseImageRebuild:
		return attentionRebuildBase(ctx, c, prog, stderr, it, f)
	case "node_cert":
		return attentionRenewCert(ctx, c, prog, stderr, it, f)
	case attention.KindDBSecurityUpdates:
		return attentionDBPatches(ctx, c, prog, stderr, it, f)
	case attention.KindAppAddressBroken:
		return attentionFixAddress(ctx, c, prog, stderr, it, f)
	case attention.KindNodeDrainStopped:
		return attentionUncordon(ctx, c, prog, stderr, it, f)
	case kindDomainCertFailed:
		return attentionDomainCert(ctx, c, prog, stderr, it, f)
	case kindBackupUnprotected:
		return attentionProtect(ctx, c, prog, stderr, it, f)
	case kindRestoreUnproven:
		return attentionRestoreTests(ctx, c, prog, stderr, it, f)
	case "node_agent":
		return attentionAgentUpdate(ctx, c, prog, it)
	case attention.KindBuildQueuePaused:
		return attentionResumeQueue(ctx, c, prog, stderr, it, f)
	case attention.KindSQLSchedulePaused:
		return attentionResumeSQLSchedule(ctx, c, prog, stderr, it, f)
	case attention.KindPluginDown:
		return attentionRestartPlugin(ctx, c, prog, stderr, it, f)
	case attention.KindStatusWebhookPaused:
		return attentionResumeStatusWebhook(ctx, c, prog, stderr, it, f)
	case attention.KindNotificationChannelFailing:
		return attentionTestChannel(ctx, c, prog, stderr, it, f)
	case attention.KindExternalAppDown:
		return attentionStartExternalApp(ctx, c, prog, stderr, it, f)
	case attention.KindEnvChanged:
		return attentionApplyEnv(ctx, c, prog, stderr, it, f)
	case kindDeployInterrupted:
		return attentionRedeployInterrupted(ctx, c, prog, stderr, it, f)
	case kindScheduledMissed:
		return attentionDeployMissed(ctx, c, prog, stderr, it, f)
	case kindPreviewStuck:
		return attentionRedeployPreviews(ctx, c, prog, stderr, it, f)
	case kindPipelineFailed:
		return attentionRerunPipeline(ctx, c, prog, stderr, it, f)
	case kindServiceBackupFailed:
		return attentionServiceBackup(ctx, c, prog, stderr, it, f)
	case kindStackSyncFailed, kindStackSyncPending:
		return attentionRefreshStack(ctx, c, prog, stderr, it, f)
	case kindPluginSourceFailing:
		return attentionRefreshPluginSource(ctx, c, prog, stderr, it, f)
	case attention.KindMonitorPaused:
		return attentionResumeMonitor(ctx, c, prog, stderr, it, f)
	case attention.KindBackupPaused:
		return attentionResumeBackup(ctx, c, prog, stderr, it, f)
	case attention.KindTaskDisabled:
		return attentionEnableTask(ctx, c, prog, stderr, it, f)
	case attention.KindBucketWebhookFailing:
		return attentionResendWebhook(ctx, c, prog, stderr, it, f)
	case attention.KindSleepScheduleFailing:
		return attentionRunSleepSchedule(ctx, c, prog, stderr, it, f)
	case attention.KindErrorsAfterDeploy:
		return attentionRollbackErrors(ctx, c, prog, stderr, it, f)
	case attention.KindWebhookSilent:
		return attentionRegisterWebhook(ctx, c, prog, stderr, it, f)
	case attention.KindForcedStop:
		return attentionFixStops(ctx, c, prog, stderr, it, f)
	case attention.KindLogArchiveFailing:
		return attentionDumpLogs(ctx, c, stderr, it, f)
	case attention.KindImageGone:
		return attentionKeepImage(ctx, c, stderr, it, f)
	case attention.KindScheduleFailing:
		return attentionRunSchedule(ctx, c, stderr, it, f)
	case attention.KindSQLScheduleFailing:
		return attentionRunSQLSchedule(ctx, c, prog, stderr, it, f)
	case attention.KindPipelineSyncFailing:
		return attentionSyncPipelines(ctx, c, stderr, it, f)
	case attention.KindBucketExpiryFailing:
		return attentionSweepBucket(ctx, c, stderr, it, f)
	case attention.KindBackupVerifyFailed:
		return attentionVerifyBackup(ctx, c, prog, stderr, it, f)
	case "backup_recovery_rehearsal":
		return attentionRehearse(ctx, c, prog, stderr, it, f)
	case attention.KindSelfUpgradeFailed:
		return attentionRetryUpgrade(ctx, c, stderr, it, f)
	case attention.KindDatabaseCollation:
		return attentionRebuildIndexes(ctx, c, prog, stderr, it, f)
	case attention.KindDatabaseCopyBroken:
		return attentionRecreateCopy(ctx, c, prog, stderr, it, f)
	case attention.KindResourceAdvice:
		return attentionApplyAdvice(ctx, c, prog, stderr, it, f)
	default:
		return attentionFixParity(ctx, c, prog, stderr, it, f)
	}
	return noAttentionFix(it, it.Command)
}

func noAttentionFix(it attention.Item, next string) (any, func(io.Writer), error) {
	detail := "no automatic fix: " + it.Action
	if why := attention.NoCommandReason(it.Kind); next == "" && why != "" {
		detail += " (no CLI command: " + why + ")"
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: detail, Next: next})
}

func attentionRetry(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	failed, err := c.ListFailedDeploys(ctx, "24h")
	if err != nil {
		return nil, nil, fmt.Errorf("list failed deploys: %w", err)
	}
	for _, d := range failed {
		if d.ServiceName == it.Subject {
			return retryFailedDeploy(ctx, c, prog, stderr, it.ID, d, f.dryRun, f.yes, f.expect)
		}
	}
	return nil, nil, newValidationError("%s has no current failed deploy", it.Subject)
}

func attentionBackup(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	target := f.target
	if target == "" {
		id, err := soleBackupTarget(ctx, c, prog)
		if err != nil {
			return nil, nil, err
		}
		target = id
	}
	_, _ = fmt.Fprintf(stderr, "back up database %s to target %s\n", it.Subject, target)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: target})
	}
	if err := checkPlanned(f.expect, target); err != nil {
		return nil, nil, err
	}
	b, err := c.TriggerBackup(ctx, it.Subject, target)
	if err != nil {
		return nil, nil, fmt.Errorf("start backup of %q: %w", it.Subject, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: "backup " + b.ID + " started",
		Next: prog + " backups list " + attention.ShellArg(it.Subject)})
}

// attentionDrill restores the newest successful backup into a scratch target.
func attentionDrill(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	backups, err := c.ListBackups(ctx, it.Subject, apiclient.ListBackupsOptions{})
	if err != nil {
		return nil, nil, fmt.Errorf("list backups of %q: %w", it.Subject, err)
	}
	for _, b := range backups {
		if b.Status != "succeeded" {
			continue
		}
		_, _ = fmt.Fprintf(stderr, "run a restore drill of database %s with backup %s\n", it.Subject, b.ID)
		if f.dryRun {
			return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
		}
		id, err := c.StartBackupDrill(ctx, b.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("start restore drill of %q: %w", it.Subject, err)
		}
		return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: "drill " + id + " started",
			Next: prog + " databases drill history " + attention.ShellArg(it.Subject)})
	}
	return nil, nil, newValidationError("%s has no successful backup to drill", it.Subject)
}

// attentionRunTask runs a failing scheduled task once. The server decides who may.
func attentionRunTask(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app, id := it.Params["app"], it.Params["task_id"]
	if app == "" || id == "" {
		return noAttentionFix(it, it.Command)
	}
	if it.Params["exec"] == "off" {
		return nil, nil, newValidationError("exec is disabled for app %q, so its tasks cannot be run", app)
	}
	_, _ = fmt.Fprintf(stderr, "run task %s of app %s once, it failed %s runs in a row\n", it.Params["name"], app, it.Params["failures"])
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Run this task", newValidationError("re-run with --yes to run the task")); err != nil {
			return nil, nil, err
		}
	}
	res, err := c.RunScheduledTask(ctx, app, id)
	if err != nil {
		return nil, nil, fmt.Errorf("run task of %q: %w", app, err)
	}
	detail := "run started"
	if res.RunID != "" {
		detail = "run " + res.RunID + " started"
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: detail,
		Next: prog + " jobs logs " + attention.ShellArg(app) + " " + attention.ShellArg(id)})
}

// attentionDoctorFix applies the one automatic fix for a check, after showing its plan.
func attentionDoctorFix(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, check string, f attentionFixFlags) (any, func(io.Writer), error) {
	fixes, err := c.ListFixes(ctx, "", false)
	if err != nil {
		return nil, nil, fmt.Errorf("list fixes: %w", err)
	}
	match, ok := attention.OneStepFix(fixes, check)
	if !ok {
		return noAttentionFix(it, prog+" fixes list")
	}
	plan, err := c.PreviewFix(ctx, match.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("preview fix: %w", err)
	}
	printFixDetail(stderr, plan)
	// The preview can find the fix no longer safe to run on its own.
	if plan.Kind != "auto" || !oneStepRisk(plan.Risk) || plan.Blocked != "" {
		return noAttentionFix(it, prog+" fixes preview "+attention.ShellArg(plan.ID))
	}
	deletes := plan.Risk == attention.RiskDeletes
	if deletes && f.noDelete {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "not part of --all: it deletes data",
			Next: prog + " attention fix " + attention.ShellArg(it.ID)})
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: plan.ID})
	}
	if !f.yes {
		question, refusal := "Apply the plan above", "re-run with --yes to apply the plan above"
		if deletes {
			question, refusal = "This deletes data for good. Apply the plan above", "this deletes data, re-run with --yes to apply the plan above"
		}
		if err := askOrRefuse(f.ask, stderr, question, newValidationError("%s", refusal)); err != nil {
			return nil, nil, err
		}
	}
	if err := checkPlanned(f.expect, plan.ID); err != nil {
		return nil, nil, err
	}
	apply := c.ApplyFix
	if deletes {
		apply = c.ApplyFixConfirmed
	}
	res, err := apply(ctx, plan.ID, nil)
	if err != nil {
		return nil, nil, fmt.Errorf("apply fix: %w", err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: res.Outcome + ": " + res.Detail})
}
