package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

const (
	kindDeployInterrupted = "deploy_interrupted"
	kindScheduledMissed   = "scheduled_deploy_missed"
	kindPreviewStuck      = "preview_stuck"
)

// attentionRedeployInterrupted deploys the interrupted attempt's image again.
func attentionRedeployInterrupted(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: cc84ce38c7ba
	app, id := it.Params["app"], it.Params["deploy"]
	if app == "" || id == "" {
		return nil, nil, missingParam(it, "app and deploy")
	}
	d, err := c.GetDeploy(ctx, app, id)
	if err != nil {
		return nil, nil, fmt.Errorf("read deploy of %q: %w", app, err)
	}
	return attentionDeployImage(ctx, c, prog, stderr, it, f, apiclient.DeployTriggerRequest{Image: d.Image, RerunOf: id, QueueWhileOffline: true}, app)
}

// attentionDeployMissed runs a missed image schedule now.
func attentionDeployMissed(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app, id := it.Params["app"], it.Params["scheduled_deploy_id"]
	if app == "" || id == "" {
		return nil, nil, missingParam(it, "app and scheduled_deploy_id")
	}
	s, err := c.GetScheduledDeploy(ctx, app, id)
	if err != nil {
		return nil, nil, fmt.Errorf("read scheduled deploy of %q: %w", app, err)
	}
	return attentionDeployImage(ctx, c, prog, stderr, it, f, apiclient.DeployTriggerRequest{Image: s.Image, QueueWhileOffline: true}, app)
}

func attentionDeployImage(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags, req apiclient.DeployTriggerRequest, app string) (any, func(io.Writer), error) {
	arg := attention.ShellArg(app)
	if req.Image == "" {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no image to deploy, git and promote runs are started from the dashboard",
			Next: prog + " apps diagnose " + arg})
	}
	current, err := c.GetApp(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("read app %q: %w", app, err)
	}
	_, _ = fmt.Fprintf(stderr, "deploy %s\n  image now:    %s\n  image to run: %s\n", app, orDash(current.Image), req.Image)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Deploy this image", newValidationError("re-run with --yes to deploy the image above")); err != nil {
			return nil, nil, err
		}
	}
	res, err := c.DeployAppWith(ctx, app, req)
	if refused, ok := protectedEnvironmentError(err); ok {
		return nil, nil, newValidationError("%s\nnothing was deployed; to confirm it run: %s apps deploy %s --image %s --confirm",
			refused.Message, prog, arg, attention.ShellArg(req.Image))
	}
	if err != nil {
		return nil, nil, fmt.Errorf("deploy %q: %w", app, err)
	}
	if a := res.PendingApproval; a != nil {
		return actionOutput(actionResult{ID: it.ID, Status: actionPending, Detail: "waiting for a second person to approve, nothing deployed yet",
			Next: prog + " deploy-approvals get " + attention.ShellArg(a.ID)})
	}
	if w := res.WaitingForNode; w != nil {
		return actionOutput(actionResult{ID: it.ID, Status: actionPending, Detail: "server " + w.Node + " is offline, the change is queued",
			Next: prog + " apps status " + arg})
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: "deploy started " + res.DeployID, Next: prog + " apps status " + arg})
}

// attentionRedeployPreviews redeploys an app's failed previews, one at a time.
func attentionRedeployPreviews(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	if app == "" {
		return nil, nil, missingParam(it, "app")
	}
	previews, err := c.ListPreviewEnvironments(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("list previews of %q: %w", app, err)
	}
	var failed []int
	for _, p := range previews {
		if p.Status == "failed" {
			failed = append(failed, p.PRNumber)
		}
	}
	if len(failed) == 0 {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "no failed preview of " + app + " to redeploy"})
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     fmt.Sprintf("redeploy the failed previews of %s: pull requests %v", app, failed),
		question: "Redeploy these previews", refusal: "re-run with --yes to redeploy the previews",
		status: actionStarted, detail: fmt.Sprintf("%d preview(s) redeploying", len(failed)), next: prog + " attention",
		run: func() error {
			for _, pr := range failed {
				if _, err := c.RedeployPreviewEnvironment(ctx, app, pr, ""); err != nil {
					return fmt.Errorf("redeploy preview %d of %q: %w", pr, app, err)
				}
			}
			return nil
		},
	})
}
