package main

import (
	"context"
	"fmt"
	"io"
	"strings"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// attentionFixAddress shows the address fix plan, then applies exactly that plan.
func attentionFixAddress(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 2b8f436d6856
	app, id := it.Subject, strings.TrimPrefix(it.ID, it.Kind+":")
	preview := true
	plan, err := c.FixAppAddresses(ctx, app, apiclient.AppAddressFixRequest{IDs: []string{id}, DryRun: &preview})
	if err != nil {
		return nil, nil, fmt.Errorf("plan address fix of %q: %w", app, err)
	}
	list := prog + " apps addresses " + attention.ShellArg(app)
	if len(plan.Items) == 0 || plan.Items[0].Status != "planned" {
		reason := "the finding is gone"
		if len(plan.Items) > 0 {
			reason = plan.Items[0].Reason
			if reason == "" {
				reason = plan.Items[0].Finding.NoFix
			}
		}
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no automatic fix: " + reason, Next: list})
	}
	finding := plan.Items[0].Finding
	effect := "restarts the app"
	if plan.RebuildRequired {
		effect = "needs a rebuild to take effect"
	}
	_, _ = fmt.Fprintf(stderr, "%s %s: %s (%s)\n", app, finding.Key, addressFixText(finding), effect)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: plan.PlanHash})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Apply the plan above", newValidationError("re-run with --yes to apply the plan above")); err != nil {
			return nil, nil, err
		}
	}
	if err := checkPlanned(f.expect, plan.PlanHash); err != nil {
		return nil, nil, err
	}
	apply := false
	res, err := c.FixAppAddresses(ctx, app, apiclient.AppAddressFixRequest{IDs: []string{id}, PlanHash: plan.PlanHash, DryRun: &apply})
	if err != nil {
		return nil, nil, fmt.Errorf("fix address of %q: %w", app, err)
	}
	if len(res.Items) == 0 {
		return nil, nil, fmt.Errorf("fix address of %q: the server changed nothing", app)
	}
	switch done := res.Items[0]; done.Status {
	case "refused", "failed":
		return nil, nil, fmt.Errorf("fix address of %q: %s %s", app, done.Status, done.Reason)
	default:
		return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: done.Status, Next: list})
	}
}

// attentionUncordon reopens a server whose drain stopped. Draining again stays a separate command.
func attentionUncordon(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	name := it.Params["name"]
	if name == "" {
		name = it.Subject
	}
	_, _ = fmt.Fprintf(stderr, "uncordon server %s, it accepts new apps and databases again\n", name)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed", plan: it.Subject})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Uncordon this server", newValidationError("re-run with --yes to uncordon the server")); err != nil {
			return nil, nil, err
		}
	}
	if err := checkPlanned(f.expect, it.Subject); err != nil {
		return nil, nil, err
	}
	if _, err := c.UncordonNode(ctx, it.Subject); err != nil {
		return nil, nil, fmt.Errorf("uncordon %q: %w", name, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: "uncordoned",
		Next: prog + " nodes drains " + attention.ShellArg(it.Subject)})
}
