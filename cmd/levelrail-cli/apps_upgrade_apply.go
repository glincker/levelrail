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

// runAppsUpgrade applies the template upgrade plan to an app and follows it
// until the new release is stable or has been rolled back.
func runAppsUpgrade(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps upgrade", "print the result as JSON to stdout and nothing else", stderr)
	yes := fs.Bool("yes", false, "apply the upgrade; without it only the plan is shown")
	acceptCaps := fs.Bool("accept-capabilities", false, "accept the Linux capabilities the upgrade adds, as listed in the plan")
	restoreData := fs.Bool("restore-data", false, "if the upgrade is rolled back, also restore the volumes from the snapshot taken before it (overwrites data, needs root)")
	noWait := fs.Bool("no-wait", false, "return once the upgrade is started instead of following it")
	interval := fs.Duration("interval", 5*time.Second, "how often to poll the upgrade while following it")
	waitMax := fs.Duration("wait-timeout", 15*time.Minute, "stop following after this long")
	setUsage(fs, stderr, fmt.Sprintf("Usage:\n  %s apps upgrade <app-name> --yes [--restore-data] [--no-wait] [--interval D] [--wait-timeout D] [flags]\n\nApplies the current catalog template to an app deployed from one. It refuses\non blockers, snapshots the app volumes first (refusing when there is no\nsnapshot or fresh backup), deploys the new\nspec, watches the release and rolls back on a crash loop or failed deploy.\nWithout --yes it prints the plan and changes nothing.\n\nFlags:\n", prog))
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps upgrade", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	ctx := context.Background()
	if !*yes {
		plan, err := client.GetTemplateUpgradePlan(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade plan for app %q: %w", name, err))
		}
		code := writeResult(stdout, stderr, of, plan, func() { printTemplateUpgradePlan(stdout, plan) })
		// Blocked or unaccepted capability plans would be refused anyway, so do not ask.
		applicable := plan.HasChanges && len(plan.Blockers) == 0 && (len(plan.AddedCapabilities) == 0 || *acceptCaps)
		if code != exitOK || !applicable || !humanOutput(fs) || !terminalCanAnswer() {
			if code == exitOK && !jsonOut {
				_, _ = fmt.Fprintf(stderr, "nothing applied: re-run with --yes to upgrade %s\n", name)
			}
			return code
		}
		if err := askApply(stdinSource, stderr, "Upgrade "+name+" as planned above", false, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
	}
	var accepted []string
	if plan, perr := client.GetTemplateUpgradePlan(ctx, name); perr == nil && len(plan.AddedCapabilities) > 0 {
		if !*acceptCaps {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade of app %q adds capabilities (%s); review them and re-run with --accept-capabilities", name, strings.Join(plan.AddedCapabilities, ", ")))
		}
		accepted = plan.AddedCapabilities
	}
	run, err := client.ApplyTemplateUpgrade(ctx, name, true, accepted, *restoreData)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade app %q: %w", name, err))
	}
	var waitErr error
	if !*noWait {
		run, waitErr = followTemplateUpgrade(ctx, client, name, run, *interval, *waitMax)
		var ended *waitEndedError
		if waitErr != nil && !errors.As(waitErr, &ended) {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("follow upgrade of app %q: %w", name, waitErr))
		}
	}
	code := writeResult(stdout, stderr, of, run, func() { printTemplateUpgradeRun(stdout, run) })
	if waitErr != nil {
		check := prog + " api /api/v1/apps/" + apiclient.PathEscape(name) + "/template-upgrade/run"
		_, _ = fmt.Fprintf(stderr, "%s: upgrade of app %q: %v\n", prog, name, withResume(waitErr, check))
		return exitDeployTimeout
	}
	if code == exitOK && run.State != "succeeded" && run.State != "watching" {
		return exitDeployFailed
	}
	return code
}

// followTemplateUpgrade returns the last run read; a waitEndedError means it was still unfinished.
func followTemplateUpgrade(ctx context.Context, client *Client, name string, run apiclient.TemplateUpgradeRun, every, limit time.Duration) (apiclient.TemplateUpgradeRun, error) {
	return pollUntil(ctx, limit, every, run,
		func(ctx context.Context) (apiclient.TemplateUpgradeRun, error) {
			return client.GetTemplateUpgradeRun(ctx, name)
		},
		func(r apiclient.TemplateUpgradeRun) bool { return r.State != "watching" })
}

func printTemplateUpgradeRun(out io.Writer, r apiclient.TemplateUpgradeRun) {
	_, _ = fmt.Fprintf(out, "%s: %s (revision %d -> %d)\n", r.AppID, r.State, r.FromRevision, r.ToRevision)
	if r.Message != "" {
		_, _ = fmt.Fprintln(out, r.Message)
	}
	if r.RollbackRevision > 0 {
		_, _ = fmt.Fprintf(out, "rolled back as revision %d\n", r.RollbackRevision)
	}
}
