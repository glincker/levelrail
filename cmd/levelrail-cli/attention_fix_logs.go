package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// attentionResendLogs sends the lines a drain missed, after showing the plan.
func attentionResendLogs(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 917068338eb0
	app := it.Params["app"]
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	plan, err := c.GetMissedLogs(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("get missed logs of app %q: %w", app, err)
	}
	printLogResendPlan(stderr, plan)
	if plan.Lines == 0 {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no stored lines to send"})
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: plan.PlanID})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Send these lines", newValidationError("re-run with --yes to send these lines")); err != nil {
			return nil, nil, err
		}
	}
	if err := checkPlanned(f.expect, plan.PlanID); err != nil {
		return nil, nil, err
	}
	status, err := c.StartLogResend(ctx, app, apiclient.LogResendRequest{PlanID: plan.PlanID})
	if err != nil {
		return nil, nil, fmt.Errorf("resend logs of app %q: %w", app, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: fmt.Sprintf("resend %s, %d lines", status.State, status.Total),
		Next: prog + " apps log-drain resend " + attention.ShellArg(app) + " --status"})
}

// Mirrors maxLogBudgetMB in internal/api/log_budget.go.
const maxLogBudgetMiB = 1 << 20

// attentionRaiseLogBudget doubles an app's log budget, as the Status page button does.
func attentionRaiseLogBudget(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Subject
	budget, err := c.GetLogBudget(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("get log budget of app %q: %w", app, err)
	}
	from := max(1, budget.EffectiveMaxByte>>20)
	to := min(from*2, maxLogBudgetMiB)
	if to <= from {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "the log budget is already at the server maximum",
			Next: prog + " apps log-budget get " + attention.ShellArg(app)})
	}
	plan := fmt.Sprintf("%d MiB to %d MiB", from, to)
	_, _ = fmt.Fprintf(stderr, "raise the log budget of app %s from %s\n", app, plan)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: plan})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Double the log budget", newValidationError("re-run with --yes to double the log budget")); err != nil {
			return nil, nil, err
		}
	}
	if err := checkPlanned(f.expect, plan); err != nil {
		return nil, nil, err
	}
	if _, err := c.SetLogBudget(ctx, app, to); err != nil {
		return nil, nil, fmt.Errorf("set log budget of app %q: %w", app, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: "log budget raised from " + plan})
}
