package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// Mirrors kindLogDrainFailing in internal/api/attention_log_drain.go.
const kindLogDrainFailing = "log_drain_failing"

// drainCredentialField is the write only field holding this drain's credential, empty when it has none.
func drainCredentialField(d apiclient.LogDrainResource) string {
	switch {
	case d.Type == "splunk" || d.Type == "elasticsearch":
		return "token"
	case d.Type == "http" && d.HeaderName != "":
		return "header_value"
	}
	return ""
}

// readDrainCredential takes the value from a file or a hidden prompt, never from an argument.
func readDrainCredential(tokenFile string, stderr io.Writer) (string, error) {
	var raw string
	var err error
	tty := lockStdinIsTTY(stdinSource)
	switch {
	case tty && (tokenFile == "" || tokenFile == "-"):
		raw, err = promptHidden(stderr, "New log drain credential: ")
	case tokenFile == "-":
		var data []byte
		data, err = io.ReadAll(io.LimitReader(stdinSource, 16<<10))
		raw = string(data)
	case tokenFile != "":
		raw, err = readSecretFileOrStdin(tokenFile)
	default:
		return "", newValidationError("pass --token-file with the new credential")
	}
	if err != nil {
		return "", fmt.Errorf("read the credential: %w", err)
	}
	if raw = strings.TrimSpace(raw); raw == "" {
		return "", newValidationError("no credential was given")
	}
	return raw, nil
}

// attentionReplaceDrainToken stores a new credential on a failing drain, as the dashboard dialog does.
func attentionReplaceDrainToken(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	drain, err := c.GetLogDrain(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("get log drain of app %q: %w", app, err)
	}
	field := drainCredentialField(drain)
	if field == "" {
		return noAttentionFix(it, prog+" apps log-drain get "+attention.ShellArg(app))
	}
	_, _ = fmt.Fprintf(stderr, "replace the stored credential of the %s drain to %s for app %s\n", drain.Type, drain.Target, app)
	if drain.HeaderName != "" {
		_, _ = fmt.Fprintf(stderr, "  header: %s\n", drain.HeaderName)
	}
	if drain.Username != "" {
		_, _ = fmt.Fprintf(stderr, "  user: %s\n", drain.Username)
	}
	shown := drain.Type + "\x00" + drain.Target + "\x00" + drain.HeaderName + "\x00" + drain.Username
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: shown})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Replace the credential", newValidationError("re-run with --yes to replace the credential")); err != nil {
			return nil, nil, err
		}
	}
	value, err := readDrainCredential(f.tokenFile, stderr)
	if err != nil {
		return nil, nil, err
	}
	// A new credential must not follow a destination that changed while it was typed.
	now, err := c.GetLogDrain(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("get log drain of app %q: %w", app, err)
	}
	if now.Type+"\x00"+now.Target+"\x00"+now.HeaderName+"\x00"+now.Username != shown {
		return nil, nil, newValidationError("the log drain of app %q changed since it was shown, nothing was saved: re-run", app)
	}
	_, err = c.UpdateLogDrain(ctx, app, map[string]any{field: value, "expected_type": drain.Type, "expected_target": drain.Target})
	var apiErr *apiclient.APIError
	if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict {
		return nil, nil, fmt.Errorf("the log drain of app %q changed since it was read, nothing was saved, re-run: %w", app, err)
	}
	if err != nil {
		return nil, nil, fmt.Errorf("update log drain of app %q: %w", app, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: "credential replaced, new lines use it",
		Next: prog + " apps log-drain get " + attention.ShellArg(app)})
}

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
