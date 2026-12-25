package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/fixit"
)

const appsRepairUsageText = `Usage:
  %[1]s apps repair <name> [--deploy ID]                      open the repair of a failed deploy and list proposals
  %[1]s apps repair <name> --session ID [--wait]              show where a repair stands
  %[1]s apps repair <name> --session ID --approve N --rev R [--wait]  apply proposal N and redeploy
  %[1]s apps repair <name> --session ID --close               end the repair
  %[1]s apps repair <name> --list                             list this app's repairs
  %[1]s apps repair <name> --repo-fix [--deploy ID]           show the repository change that fixes a failed build
  %[1]s apps repair <name> --open-pr CODE --digest D --deploy ID  open a pull request with the change you reviewed

Fixes are deterministic proposals; no external model is called and nothing
changes until a proposal is approved. Approving needs the same permissions as
making the change and deploying it yourself. A repair is reported fixed only
once the new release is healthy.

Flags:
`

type repairFlags struct {
	deploy, session, reason string
	approve, rev            int
	list, closeIt, wait     bool
	confirm, override       bool
	interval, timeout       time.Duration
	inputs                  stringMapFlag
	repoFix                 bool
	openPR, digest          string
}

func runAppsRepair(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 6c06ccccafa3
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps repair", "print the repair session as JSON to stdout and nothing else", stderr)
	f := repairFlags{inputs: stringMapFlag{}}
	fs.StringVar(&f.deploy, "deploy", "", "repair a specific failed deploy attempt ID instead of the newest one")
	fs.StringVar(&f.session, "session", "", "an existing repair session ID")
	fs.IntVar(&f.approve, "approve", 0, "approve proposal number N of --session")
	fs.IntVar(&f.rev, "rev", 0, "with --approve, the session revision you reviewed, as printed with the proposals")
	fs.Var(f.inputs, "input", "with --approve, a value the proposal asks for, as FIELD=VALUE, repeatable")
	fs.BoolVar(&f.confirm, "confirm", false, "with --approve, request the deploy approval a protected environment needs")
	fs.BoolVar(&f.override, "override-freeze", false, "with --approve, redeploy during a deploy freeze")
	fs.StringVar(&f.reason, "override-reason", "", "why the freeze is overridden")
	fs.BoolVar(&f.closeIt, "close", false, "end --session")
	fs.BoolVar(&f.list, "list", false, "list this app's repair sessions")
	fs.BoolVar(&f.wait, "wait", false, "wait until the repair result is known; exits non-zero unless fixed")
	fs.DurationVar(&f.interval, "poll-interval", 5*time.Second, "with --wait, how often to check")
	fs.DurationVar(&f.timeout, "timeout", 20*time.Minute, "with --wait, how long to wait")
	fs.BoolVar(&f.repoFix, "repo-fix", false, "show the file change in the repository that would fix a failed build (GitHub)")
	fs.StringVar(&f.openPR, "open-pr", "", "open a pull request with the change of this code, as printed by --repo-fix")
	fs.StringVar(&f.digest, "digest", "", "with --open-pr, the digest of the change you reviewed")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, appsRepairUsageText, prog)
		fs.PrintDefaults()
	}
	client, name, jsonOut, of, exitCode, ok := parseSingleArgClient(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, stderr, singleArgCmd{prog, "apps repair", "app name"}, lookupEnv)
	if !ok {
		return exitCode
	}
	if f.session == "" && (f.approve != 0 || f.closeIt) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--approve and --close need --session ID, so you approve a proposal you have seen"))
	}
	if f.approve != 0 && f.rev == 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--approve needs --rev, printed with the proposals you reviewed"))
	}
	if f.openPR != "" && (f.digest == "" || f.deploy == "") {
		return reportError(stdout, stderr, jsonOut, newValidationError("--open-pr needs --digest and --deploy, printed by --repo-fix with the change you reviewed"))
	}
	ctx := context.Background()
	if f.repoFix || f.openPR != "" {
		return runRepoFix(ctx, prog, client, name, f, stdout, stderr, jsonOut, of)
	}
	if f.list {
		sessions, err := client.ListRepairs(ctx, name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("list repairs of %q: %w", name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, sessions, func() {
			if len(sessions) == 0 {
				_, _ = fmt.Fprintln(stdout, "no repair sessions")
			}
			for _, s := range sessions {
				_, _ = fmt.Fprintf(stdout, "%s  %s  deploy %s  attempts %d/%d\n", s.ID, s.Status, s.FailedDeployID, s.Used(), s.MaxAttempts)
			}
		})
	}

	var s apiclient.RepairSession
	var err error
	switch {
	case f.closeIt:
		s, err = client.CloseRepair(ctx, name, f.session)
	case f.approve != 0:
		s, err = client.ApproveRepair(ctx, name, f.session, apiclient.RepairApproval{
			Proposal: f.approve, Rev: f.rev, Inputs: f.inputs, Confirm: f.confirm, OverrideFreeze: f.override, OverrideReason: f.reason,
		})
	case f.session != "":
		s, err = client.GetRepair(ctx, name, f.session)
	default:
		s, err = client.OpenRepair(ctx, name, f.deploy)
	}
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("repair %q: %w", name, err))
	}
	if f.wait {
		deadline := time.Now().Add(f.timeout)
		for repairPending(s) && time.Now().Before(deadline) {
			time.Sleep(f.interval)
			if s, err = client.GetRepair(ctx, name, s.ID); err != nil {
				return reportError(stdout, stderr, jsonOut, fmt.Errorf("repair %q: %w", name, err))
			}
		}
	}
	code := writeScheduledTaskResult(stdout, stderr, of, s, func() { printRepair(stdout, prog, s) })
	switch {
	case code != exitOK || !f.wait:
		return code
	case repairPending(s):
		return exitDeployTimeout
	case s.Status != fixit.RepairFixed:
		return exitDeployFailed
	}
	return exitOK
}

func repairPending(s apiclient.RepairSession) bool {
	return s.Status == fixit.RepairApplying || s.Status == fixit.RepairVerifying || s.Status == fixit.RepairAwaitingApproval
}

func printRepair(out io.Writer, prog string, s apiclient.RepairSession) {
	_, _ = fmt.Fprintf(out, "repair %s of %s: %s (attempts %d/%d)\n", s.ID, s.App, s.Status, s.Used(), s.MaxAttempts)
	if s.Detail != "" {
		_, _ = fmt.Fprintf(out, "%s\n", s.Detail)
	}
	for _, a := range s.Attempts {
		_, _ = fmt.Fprintf(out, "  attempt %d: %s [%s] %s\n", a.N, a.Label, a.Outcome, a.Detail)
	}
	if s.Status != fixit.RepairOpen {
		return
	}
	_, _ = fmt.Fprintln(out, "\nproposals:")
	for _, p := range s.Proposals {
		note := ""
		if !p.Appliable {
			note = " (advice only)"
		}
		_, _ = fmt.Fprintf(out, "%d. %s%s\n", p.N, p.Label, note)
		var needs []string
		for _, c := range p.Changes {
			if c.NeedsInput {
				needs = append(needs, "--input "+c.Field+"=VALUE")
				_, _ = fmt.Fprintf(out, "     %s: needs a value\n", c.Field)
				continue
			}
			from := c.From
			if c.FromHidden {
				from = "(hidden)"
			}
			_, _ = fmt.Fprintf(out, "     %s: %q -> %q\n", c.Field, from, c.To)
		}
		if p.Hint != "" {
			_, _ = fmt.Fprintf(out, "     %s\n", p.Hint)
		}
		if p.Appliable {
			_, _ = fmt.Fprintf(out, "     approve: %s apps repair %s --session %s --approve %d --rev %d %s\n", prog, s.App, s.ID, p.N, s.Rev, strings.Join(needs, " "))
		}
	}
}
