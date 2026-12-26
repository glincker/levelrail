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

const rebuildBaseAction = "rebuild-base-image"

// attentionEndMaintenance turns off the maintenance page after showing what it says now.
func attentionEndMaintenance(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: a2d0b9aae6f0
	app, domain := it.Params["app"], it.Subject
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	m, err := c.GetDomainMaintenance(ctx, app, domain)
	if err != nil {
		return nil, nil, fmt.Errorf("read maintenance of %q: %w", domain, err)
	}
	if !m.Enabled {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "maintenance is already off for " + domain})
	}
	// The planned end, alert silence and status page window all matter before ending it.
	_, _ = fmt.Fprintf(stderr, "end maintenance of app %s, visitors reach it again\n", app)
	printDomainMaintenanceHuman(stderr, m)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "End maintenance", newValidationError("re-run with --yes to end maintenance")); err != nil {
			return nil, nil, err
		}
	}
	if _, err := c.ClearDomainMaintenance(ctx, app, domain); err != nil {
		return nil, nil, fmt.Errorf("end maintenance of %q: %w", domain, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: "maintenance is off for " + domain,
		Next: prog + " domains maintenance get " + attention.ShellArg(app) + " " + attention.ShellArg(domain)})
}

// attentionRebuildBase previews the bulk rebuild and then applies it to exactly the apps shown.
func attentionRebuildBase(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	plan, err := c.BulkApps(ctx, apiclient.BulkAppsRequest{Action: rebuildBaseAction, DryRun: true})
	if err != nil {
		return nil, nil, fmt.Errorf("preview rebuild: %w", err)
	}
	var targets []string
	for _, r := range plan.Results {
		printBulkResult(stderr, r)
		if r.Status == "would_apply" {
			targets = append(targets, r.Name)
		}
	}
	if len(targets) == 0 {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no app can be rebuilt"})
	}
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		refusal := newValidationError("re-run with --yes to rebuild %d app(s): %s", len(targets), strings.Join(targets, ", "))
		if err := askOrRefuse(f.ask, stderr, fmt.Sprintf("Rebuild %d app(s): %s", len(targets), strings.Join(targets, ", ")), refusal); err != nil {
			return nil, nil, err
		}
	}
	res, err := c.BulkApps(ctx, apiclient.BulkAppsRequest{Action: rebuildBaseAction, Names: targets, ConfirmCount: len(targets)})
	if err != nil {
		return nil, nil, fmt.Errorf("start rebuild: %w", err)
	}
	for _, r := range res.Results {
		printBulkResult(stderr, r)
	}
	if bad := len(targets) - res.Counts["ok"]; bad > 0 {
		return nil, nil, fmt.Errorf("%d of %d app(s) were not rebuilt, see the lines above", bad, len(targets))
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: fmt.Sprintf("rebuild of %d app(s) started", len(targets)),
		Next: prog + " builds queue"})
}

func printBulkResult(w io.Writer, r apiclient.BulkAppResult) {
	line := r.Name + " " + r.Status
	if r.Before != "" || r.After != "" {
		line += "  " + r.Before + " -> " + r.After
	}
	if r.Message != "" {
		line += "  " + r.Message
	}
	_, _ = fmt.Fprintln(w, line)
}

func attentionNode(ctx context.Context, c *Client, name string) (apiclient.NodeResource, error) {
	nodes, err := c.ListNodes(ctx)
	if err != nil {
		return apiclient.NodeResource{}, fmt.Errorf("list nodes: %w", err)
	}
	for _, n := range nodes {
		if n.Name == name {
			return n, nil
		}
	}
	return apiclient.NodeResource{}, newValidationError("server %q was not found", name)
}

// attentionRenewCert asks a connected agent for a new certificate, otherwise names the re-enroll command.
func attentionRenewCert(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	n, err := attentionNode(ctx, c, it.Subject)
	if err != nil {
		return nil, nil, err
	}
	reenroll := func(why string) (any, func(io.Writer), error) {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "not renewed: " + why,
			Next: prog + " nodes reenroll-token " + attention.ShellArg(n.ID)})
	}
	if n.Cert != nil && (n.Cert.State == "expired" || n.Cert.State == "revoked") {
		return reenroll("the certificate is " + n.Cert.State + ", the server must re-enroll")
	}
	if n.Status == "offline" || n.Status == "pending" {
		return reenroll("the server is " + n.Status + ". It renews by itself if it reconnects before expiry")
	}
	_, _ = fmt.Fprintf(stderr, "renew the agent certificate of %s\n", n.Name)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if err := c.RenewNodeCert(ctx, n.ID); err != nil {
		var refused *apiclient.APIError
		if errors.As(err, &refused) && refused.StatusCode == http.StatusConflict {
			return reenroll(refused.Message)
		}
		return nil, nil, fmt.Errorf("renew certificate of %q: %w", n.Name, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: "renewal requested",
		Next: prog + " nodes security " + attention.ShellArg(n.ID)})
}

// attentionAgentUpdate only explains: the one apply call the server has is "update anyway",
// which skips the hold, window and channel, so it stays a deliberate operator command.
func attentionAgentUpdate(ctx context.Context, c *Client, prog string, it attention.Item) (any, func(io.Writer), error) {
	n, err := attentionNode(ctx, c, it.Subject)
	if err != nil {
		return nil, nil, err
	}
	d, err := c.GetNodeAgentUpdate(ctx, n.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("read agent update of %q: %w", n.Name, err)
	}
	detail := "nothing changed: " + d.Reason
	switch {
	case d.Held:
		detail = "nothing changed: the server is on hold, its agent updates after the hold is removed"
	case d.Waiting != "":
		detail = "nothing changed: " + d.Waiting
	case d.AutoApply:
		detail = "nothing to run: the agent updates itself on its next check"
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: detail,
		Next: prog + " nodes agent-update " + attention.ShellArg(n.ID)})
}
