package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
)

func printInstall(out io.Writer, s apiclient.SelfUpgradeStatus) {
	i := s.Install
	if i == nil {
		return
	}
	runs := i.Kind
	for _, extra := range []string{i.Manager, i.Host} {
		if extra != "" {
			runs += ", " + extra
		}
	}
	_, _ = fmt.Fprintf(out, "runs as:         %s\n", runs)
	if i.Blocker == "" {
		_, _ = fmt.Fprintln(out, "self-upgrade:    ready")
	} else {
		_, _ = fmt.Fprintf(out, "self-upgrade:    blocked: %s\n", i.Reason)
		if i.FixCommand != "" {
			_, _ = fmt.Fprintf(out, "fix:             %s\n", i.FixCommand)
		}
		if i.ManualCommand != "" {
			_, _ = fmt.Fprintf(out, "by hand:         %s\n", i.ManualCommand)
		}
	}
	if i.PinnedImage != "" {
		_, _ = fmt.Fprintf(out, "pinned image:    %s\n", i.PinnedImage)
	}
	if s.LastBackupAt != "" {
		_, _ = fmt.Fprintf(out, "last backup:     %s\n", s.LastBackupAt)
	}
}

func printAttemptStatus(out io.Writer, s apiclient.SelfUpgradeStatus) {
	if r := s.Running; r != nil {
		_, _ = fmt.Fprintf(out, "upgrade running: %s to %s (attempt %s, step %s, started %s)\n", r.FromVersion, r.ToVersion, r.ID, r.CurrentStep, r.StartedAt)
	}
	if l := s.LastFinished; l != nil {
		verified := ""
		if l.Outcome == "succeeded" {
			verified = ", verification failed"
			if s.Verified {
				verified = ", verification passed"
			}
		}
		_, _ = fmt.Fprintf(out, "last upgrade:    %s, %s to %s, finished %s (attempt %s%s)\n", l.Outcome, l.FromVersion, l.ToVersion, l.FinishedAt, l.ID, verified)
	}
}

// runUpgradeStatus implements "upgrade status": the install's upgrade state
// and the reason, read-only (no backup is taken).
func runUpgradeStatus(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "upgrade status", "print the status as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	pre, err := client.GetUpdatePreflight(context.Background())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade status: %w", err))
	}
	attempts, attemptsErr := client.GetSelfUpgradeStatus(context.Background())
	if err := renderResult(stdout, of.Format, of.Query, pre, func() {
		printUpgradeStatus(stdout, pre)
		if attemptsErr == nil {
			printInstall(stdout, attempts)
			printAttemptStatus(stdout, attempts)
		}
	}); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printUpgradeStatus(out io.Writer, p updatePreflight) {
	_, _ = fmt.Fprintf(out, "running version: %s\n", p.CurrentVersion)
	if p.LatestVersion != nil {
		_, _ = fmt.Fprintf(out, "latest release:  %s\n", *p.LatestVersion)
	}
	_, _ = fmt.Fprintf(out, "state:           %s\n", p.State)
	_, _ = fmt.Fprintf(out, "reason:          %s\n", p.StateReason)
	if p.DBSchema != nil {
		_, _ = fmt.Fprintf(out, "database schema: %d\n", *p.DBSchema)
	}
	if p.State == "upgrade_available" && p.MigrationsToApply != nil && *p.MigrationsToApply >= 0 {
		_, _ = fmt.Fprintf(out, "migrations:      %d (a restore point is taken first, then a %ds verify window)\n", *p.MigrationsToApply, p.VerifyWindowSeconds)
	}
	if p.State == "ahead_of_releases" && p.RollbackVersion != "" {
		_, _ = fmt.Fprintf(out, "rollback:        retained release %s (see `upgrade --rollback-plan %s`)\n", p.RollbackVersion, p.RollbackVersion)
	}
}

// upgradeFinding is one reason an upgrade should wait (blocker) or deserves a look (warning).
type upgradeFinding struct {
	Code    string `json:"code"`
	Message string `json:"message"`
	Fix     string `json:"fix"`
}

// upgradeReadiness is the "upgrade check" report.
type upgradeReadiness struct {
	Ready    bool             `json:"ready"`
	Blockers []upgradeFinding `json:"blockers"`
	Warnings []upgradeFinding `json:"warnings"`
}

// buildUpgradeReadiness folds the preflight, the plan and the agent skew
// report into one verdict. Plan and skew are optional: a failure there is a warning.
func buildUpgradeReadiness(pre updatePreflight, plan *apiclient.SelfUpgradePlan, skew *apiclient.NodeVersionSkew) upgradeReadiness {
	r := upgradeReadiness{Blockers: []upgradeFinding{}, Warnings: []upgradeFinding{}}
	seen := map[string]bool{}
	for _, b := range pre.Blockers {
		seen[b.Code] = true
		r.Blockers = append(r.Blockers, upgradeFinding{Code: b.Code, Message: b.Message, Fix: b.Command})
	}
	for _, c := range pre.Checks {
		if c.Status == "ok" || c.Status == "unknown" || seen[c.Code] {
			continue
		}
		f := upgradeFinding{Code: c.Code, Message: c.Message, Fix: c.Hint}
		if c.Status == "warn" || c.Status == "waiting" {
			r.Warnings = append(r.Warnings, f)
		} else if pre.Blocked {
			r.Blockers = append(r.Blockers, f)
		}
	}
	if plan != nil && !plan.CanApply && plan.CannotApplyWhy != "" {
		r.Blockers = append(r.Blockers, upgradeFinding{Code: "plan_cannot_apply", Message: plan.CannotApplyWhy, Fix: "levelrail-cli upgrade --dry-run"})
	}
	if skew != nil && skew.Behind > 0 {
		var names []string
		for _, n := range skew.Nodes {
			if n.NeedsUpdate {
				names = append(names, n.Name)
			}
		}
		// Agents normally lag until the control plane is upgraded, so skew warns instead of blocking.
		r.Warnings = append(r.Warnings, upgradeFinding{
			Code:    "agent_version_skew",
			Message: fmt.Sprintf("%d node agent(s) behind the control plane %s: %s", skew.Behind, skew.ControlPlaneVersion, strings.Join(names, ", ")),
			Fix:     "levelrail-cli nodes version-skew",
		})
	}
	r.Ready = len(r.Blockers) == 0
	return r
}

// runUpgradeCheck implements "upgrade check": exit 0 ready, 1 blocked (same as upgrade --check), 3 or 4 on API errors.
func runUpgradeCheck(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "upgrade check", "print the report as JSON to stdout and nothing else", stderr)
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return exitCode
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	pre, err := client.GetUpdatePreflight(ctx)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("upgrade check: %w", err))
	}
	var planP *apiclient.SelfUpgradePlan
	var skewP *apiclient.NodeVersionSkew
	var extra []upgradeFinding
	if plan, perr := client.GetSelfUpgradePlan(ctx, ""); perr == nil {
		planP = &plan
	} else if pre.UpdateAvailable {
		extra = append(extra, upgradeFinding{Code: "plan_unavailable", Message: perr.Error(), Fix: "levelrail-cli upgrade --dry-run"})
	}
	if skew, serr := client.GetNodeVersionSkew(ctx); serr == nil {
		skewP = &skew
	} else {
		extra = append(extra, upgradeFinding{Code: "agent_skew_unknown", Message: serr.Error(), Fix: "levelrail-cli nodes version-skew"})
	}
	rep := buildUpgradeReadiness(pre, planP, skewP)
	rep.Warnings = append(rep.Warnings, extra...)
	if err := renderResult(stdout, of.Format, of.Query, rep, func() { printUpgradeReadiness(stdout, rep) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	if !rep.Ready {
		return exitCheckFailed
	}
	return exitOK
}

func printUpgradeReadiness(out io.Writer, r upgradeReadiness) {
	_, _ = fmt.Fprintf(out, "%-8s %-22s %s\n", "STATUS", "CHECK", "DETAIL")
	for _, b := range r.Blockers {
		_, _ = fmt.Fprintf(out, "%-8s %-22s %s\n         fix: %s\n", "blocked", b.Code, b.Message, b.Fix)
	}
	for _, w := range r.Warnings {
		_, _ = fmt.Fprintf(out, "%-8s %-22s %s\n", "warn", w.Code, w.Message)
	}
	if r.Ready {
		_, _ = fmt.Fprintln(out, "ok       all checks passed: ready to upgrade")
	}
}
