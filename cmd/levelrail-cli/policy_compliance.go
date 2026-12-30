package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const (
	policyFailEnforce = "enforce"
	policyFailWarn    = "warn"
	policyModeUnknown = "unknown"

	codeEgressUnrestricted = "policy_egress_unrestricted"
)

func policyPresetsCommand() apiCmd {
	// ref: 66ebffdcec06
	return apiCmd{
		label: "policy presets",
		usage: policyUsage,
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListPolicyPresets(ctx)
			return list, func(w io.Writer) { printPolicyPresets(w, list) }, err
		},
	}
}

var policyPresetNames = map[string]string{
	"start_safe": "Start safe: everything warns, nothing is blocked",
	"production": "Production",
	"strict":     "Strict",
}

func printPolicyPresets(out io.Writer, list []apiclient.PolicyPreset) {
	for _, p := range list {
		name := policyPresetNames[p.ID]
		if name == "" {
			name = p.ID
		}
		_, _ = fmt.Fprintf(out, "%s (%s)\n", name, p.ID)
		ids := make([]string, 0, len(p.Rules))
		for id := range p.Rules {
			ids = append(ids, id)
		}
		sort.Strings(ids)
		flags := make([]string, 0, len(ids))
		for _, id := range ids {
			flags = append(flags, "--rule "+id+"="+p.Rules[id].Mode)
		}
		_, _ = fmt.Fprintf(out, "  %s\n", strings.Join(flags, " "))
	}
	_, _ = fmt.Fprintln(out, "A preset changes nothing by itself. Try one with policy check --scope org and its --rule flags, then save with policy set.")
}

// runPolicyCompliance prints the report first, then fails for CI when --fail-on asks for it.
func runPolicyCompliance(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var project, failOn string
	var report apiclient.PolicyCompliance
	cmd := apiCmd{
		label: "policy compliance",
		usage: policyUsage,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&project, "project", "", "only the apps of this project ID")
			fs.StringVar(&failOn, "fail-on", "", "exit non-zero: enforce (an app is failing) or warn (also warnings)")
		},
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			if failOn != "" && failOn != policyFailEnforce && failOn != policyFailWarn {
				return nil, nil, newValidationError("--fail-on must be enforce or warn, got %q", failOn)
			}
			var err error
			report, err = c.GetPolicyCompliance(ctx, project)
			return report, func(w io.Writer) { printPolicyCompliance(w, prog, report) }, err
		},
	}
	if code := runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv); code != exitOK || failOn == "" {
		return code
	}
	reason := policyGateFailure(report, failOn)
	if reason == "" {
		return exitOK
	}
	_, _ = fmt.Fprintf(stderr, "%s: policy compliance: %s\n", prog, reason)
	return iacExitError
}

// policyGateFailure is why a CI gate fails, or empty. A check of nothing is not a pass.
func policyGateFailure(r apiclient.PolicyCompliance, failOn string) string {
	switch {
	case r.RulesOn == 0:
		return "no rules are on, nothing was checked"
	case r.Checked == 0:
		return "no apps were checked"
	case r.Failing > 0:
		return fmt.Sprintf("%d of %d apps are failing", r.Failing, r.Checked)
	case failOn == policyFailWarn && r.Warning > 0:
		return fmt.Sprintf("%d of %d apps have warnings", r.Warning, r.Checked)
	}
	return ""
}

func printPolicyCompliance(out io.Writer, prog string, r apiclient.PolicyCompliance) {
	if r.RulesOn == 0 {
		_, _ = fmt.Fprintf(out, "no rules are on, nothing was checked. See %s policy presets\n", prog)
		return
	}
	_, _ = fmt.Fprintf(out, "%d apps checked against %d rules: %d failing, %d with warnings, %d with an exception\n",
		r.Checked, r.RulesOn, r.Failing, r.Warning, r.Excepted)
	unknown := 0
	for _, a := range r.Apps {
		_, _ = fmt.Fprintf(out, "\n%s\n", a.App)
		for _, f := range a.Findings {
			if f.Mode == policyModeUnknown {
				unknown++
			}
			printPolicyFinding(out, prog, a.App, f, r.ExceptionMaxDays)
		}
	}
	if unknown > 0 {
		_, _ = fmt.Fprintf(out, "\n%d findings are unknown: they could not be checked here, which is not a pass\n", unknown)
	}
}

func printPolicyFinding(out io.Writer, prog, app string, f apiclient.PolicyFinding, maxDays int) {
	_, _ = fmt.Fprintf(out, "  %s  %s  %s\n", f.Mode, f.Code, sanitizeServerText(f.Message))
	if e := f.Exception; e != nil {
		_, _ = fmt.Fprintf(out, "    allowed until %s by %s: %s (id %d)\n", e.ExpiresAt.Local().Format(time.DateOnly), sanitizeServerText(e.CreatedBy), sanitizeServerText(e.Reason), e.ID)
		return
	}
	switch {
	case f.Code == codeEgressUnrestricted:
		_, _ = fmt.Fprintf(out, "    %s\n", egressFixHint(prog, app))
	case f.Fix != nil && f.Fix.Automatic:
		_, _ = fmt.Fprintf(out, "    fix: %s policy fix %s %s\n", prog, shellWord(app), f.Code)
	case f.Fix != nil && f.Fix.UnavailableReason != "":
		_, _ = fmt.Fprintf(out, "    no safe fix: %s\n", sanitizeServerText(f.Fix.UnavailableReason))
	default:
		_, _ = fmt.Fprintf(out, "    next: %s\n", sanitizeServerText(f.NextAction))
	}
	// The signature rule is also enforced where images start, so it cannot be waived.
	if f.Mode != policyModeUnknown && f.Rule != "require_image_signature" {
		_, _ = fmt.Fprintf(out, "    or allow it (up to %d days): %s policy allow %s %s --until DATE --reason TEXT\n", maxDays, prog, shellWord(app), f.Rule)
	}
}

func egressFixHint(prog, app string) string {
	name := shellWord(app)
	return fmt.Sprintf("you choose the allowed hosts: %[1]s apps egress set %[2]s --allow host:port (%[1]s apps egress propose %[2]s proposes them from what it asked for)", prog, name)
}

func runPolicyFix(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var yes bool
	cmd := apiCmd{
		label: "policy fix",
		usage: policyUsage,
		args:  2,
		setup: func(fs *flag.FlagSet) { fs.BoolVar(&yes, "yes", false, "apply without asking") },
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			app, code := pos[0], pos[1]
			if code == codeEgressUnrestricted {
				return nil, nil, newValidationError("nothing is changed automatically, %s", egressFixHint(prog, app))
			}
			res, err := c.FixPolicyFinding(ctx, app, code, true, "")
			if err != nil {
				return res, nil, err
			}
			apply := yes
			if !apply && !structuredOutput && rollbackPrompts(os.Stdin) {
				printPolicyFix(stderr, res)
				apply = askYes(bufio.NewReader(os.Stdin), stderr, "Apply this change?")
			}
			if apply {
				if res, err = c.FixPolicyFinding(ctx, app, code, false, res.PlanHash); err != nil {
					return res, nil, err
				}
			}
			return res, func(w io.Writer) {
				printPolicyFix(w, res)
				switch {
				case res.PendingApproval:
					_, _ = fmt.Fprintf(w, "waiting for approval: nothing has changed yet (deploy %s)\n", orDash(res.DeployID))
				case res.Applied && res.DeployID != "":
					_, _ = fmt.Fprintf(w, "applied, deploy %s started\n", res.DeployID)
				case res.Applied:
					_, _ = fmt.Fprintln(w, "applied")
				default:
					_, _ = fmt.Fprintf(w, "preview only, nothing was changed. To apply: %s policy fix %s %s --yes\n", prog, shellWord(app), code)
				}
			}, nil
		},
	}
	return runAPICmd(prog, cmd, args, stdout, stderr, lookupEnv)
}

func printPolicyFix(out io.Writer, res apiclient.PolicyFixResult) {
	_, _ = fmt.Fprintf(out, "%s: %s\n", res.App, res.Code)
	for _, ch := range res.Changes {
		_, _ = fmt.Fprintf(out, "  %s: %s -> %s\n", ch.Field, orDash(sanitizeServerText(ch.From)), orDash(sanitizeServerText(ch.To)))
	}
	if res.Restarts {
		_, _ = fmt.Fprintln(out, "  the app restarts")
	}
}

// policyUntil reads a day (through its end, local time) or an RFC 3339 time.
func policyUntil(s string) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	day, err := time.ParseInLocation(time.DateOnly, s, time.Local)
	if err != nil {
		return time.Time{}, newValidationError("--until must be a date like 2027-01-31 or an RFC 3339 time, got %q", s)
	}
	return day.AddDate(0, 0, 1).Add(-time.Second), nil
}

func policyAllowCommand() apiCmd {
	var until, reason string
	return apiCmd{
		label: "policy allow",
		usage: policyUsage,
		args:  2,
		setup: func(fs *flag.FlagSet) {
			fs.StringVar(&until, "until", "", "last day of the exception (required)")
			fs.StringVar(&reason, "reason", "", "why the rule is waived (required)")
		},
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			if until == "" || strings.TrimSpace(reason) == "" {
				return nil, nil, newValidationError("--until and --reason are both required")
			}
			at, err := policyUntil(until)
			if err != nil {
				return nil, nil, err
			}
			e, err := c.AddPolicyException(ctx, pos[0], pos[1], reason, at)
			return e, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "%s may break %s until %s (exception %d)\n", e.App, e.Rule, e.ExpiresAt.Local().Format(time.DateOnly), e.ID)
			}, err
		},
	}
}

func policyExceptionsCommand() apiCmd {
	var app string
	return apiCmd{
		label: "policy exceptions",
		usage: policyUsage,
		setup: func(fs *flag.FlagSet) { fs.StringVar(&app, "app", "", "only this app") },
		run: func(ctx context.Context, c *Client, _ []string) (any, func(io.Writer), error) {
			list, err := c.ListPolicyExceptions(ctx, app)
			return list, func(w io.Writer) { printPolicyExceptions(w, list) }, err
		},
	}
}

func printPolicyExceptions(out io.Writer, list []apiclient.PolicyException) {
	if len(list) == 0 {
		_, _ = fmt.Fprintln(out, "no exceptions")
		return
	}
	// Active ones first, the next to end on top.
	slices.SortStableFunc(list, func(a, b apiclient.PolicyException) int {
		if a.Active != b.Active {
			if a.Active {
				return -1
			}
			return 1
		}
		return a.ExpiresAt.Compare(b.ExpiresAt)
	})
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "ID\tAPP\tRULE\tUNTIL\tSTATE\tBY\tREASON")
	for _, e := range list {
		state := "ended"
		if e.Active {
			state = "active"
		}
		_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%s\t%s\t%s\t%s\n", e.ID, e.App, e.Rule, e.ExpiresAt.Local().Format(time.DateOnly), state,
			sanitizeServerText(e.CreatedBy), sanitizeServerText(e.Reason))
	}
	_ = tw.Flush()
}

func policyUnallowCommand() apiCmd {
	return apiCmd{
		label: "policy unallow",
		usage: policyUsage,
		args:  1,
		run: func(ctx context.Context, c *Client, pos []string) (any, func(io.Writer), error) {
			id, err := strconv.ParseInt(pos[0], 10, 64)
			if err != nil {
				return nil, nil, newValidationError("the exception id must be a number, got %q", pos[0])
			}
			err = c.DeletePolicyException(ctx, id)
			return map[string]int64{"removed": id}, func(w io.Writer) {
				_, _ = fmt.Fprintf(w, "exception %d removed, its rule applies again\n", id)
			}, err
		},
	}
}
