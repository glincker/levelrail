package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// logDumpRange is the range the dashboard offers for a dump.
const logDumpRange = 24 * time.Hour

func attentionRegisterWebhook(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: a3d683180e32
	app := it.Params["app"]
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "register the webhook of " + app + " on the git host again",
		status: actionDone, detail: "webhook of " + app + " registered",
		next: prog + " apps git-source health",
		run: func() error {
			if _, err := c.RegisterGitSourceWebhook(ctx, app); err != nil {
				return fmt.Errorf("register webhook of %q: %w", app, err)
			}
			return nil
		},
	})
}

// attentionFixStops makes the change "apps stops fix" makes, with its confirm.
func attentionFixStops(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	st, err := c.GetAppStops(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("read stops of %q: %w", app, err)
	}
	next := prog + " apps stops " + attention.ShellArg(app)
	printAppStops(stderr, st)
	if st.Fix == nil {
		return noAttentionFix(it, next)
	}
	question := fmt.Sprintf("Change %s of %s from %s to %s and replace its container", st.Fix.Field, app, st.Fix.From, st.Fix.To)
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "Agent tokens are refused by the server for this change.",
		question: question, refusal: question + ": pass --yes",
		status: actionStarted, detail: "fix of " + app + " started, the next stop is measured",
		next: next,
		run: func() error {
			if _, err := c.FixAppStops(ctx, app, st); err != nil {
				var apiErr *apiclient.APIError
				if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusForbidden {
					return fmt.Errorf("fix stops of %q (agent tokens are refused, use a user token): %w", app, err)
				}
				return fmt.Errorf("fix stops of %q: %w", app, err)
			}
			return nil
		},
	})
}

// attentionDumpLogs starts the dump the dashboard form starts, to the policy's destination.
func attentionDumpLogs(ctx context.Context, c *Client, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	policies, err := c.ListLogArchivePolicies(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list log archive policies: %w", err)
	}
	target := ""
	for _, p := range policies {
		if p.AppName == app {
			target = p.TargetID
		}
	}
	if target == "" {
		return noAttentionFix(it, it.Command)
	}
	name := app
	if name == "" {
		name = "all apps"
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   fmt.Sprintf("archive the last 24 hours of logs of %s to target %s", name, target),
		status: actionStarted, detail: "log dump of " + name + " started",
		run: func() error {
			to := time.Now().UTC()
			if _, err := c.StartLogArchiveDump(ctx, apiclient.LogArchiveDumpRequest{
				AppName: app, TargetID: target,
				From: to.Add(-logDumpRange).Format(time.RFC3339), To: to.Format(time.RFC3339),
			}); err != nil {
				return fmt.Errorf("start log dump of %s: %w", name, err)
			}
			return nil
		},
	})
}

// attentionKeepImage copies an image that is still present, planned first as "images keep" does.
func attentionKeepImage(ctx context.Context, c *Client, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	if app == "" || it.Params["kept"] != "false" {
		return noAttentionFix(it, it.Command)
	}
	req := apiclient.ImageKeepRequest{Apps: []string{app}, DryRun: true}
	plan, err := c.KeepImages(ctx, req)
	if err != nil {
		return nil, nil, fmt.Errorf("plan image copy of %q: %w", app, err)
	}
	printImageKeep(stderr, plan)
	if len(plan.Items) == 0 {
		return noAttentionFix(it, it.Command)
	}
	question := "Keep a copy of the image of " + app
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "copy the image of " + app + " to the registry",
		question: question, refusal: question + ": pass --yes",
		status: actionDone, detail: "image of " + app + " kept",
		run: func() error {
			req.DryRun, req.PlanHash = false, plan.PlanHash
			res, err := runImageKeepAndWait(c, req)
			if err != nil {
				return fmt.Errorf("keep image of %q: %w", app, err)
			}
			if res.Failed > 0 {
				printImageKeep(stderr, res)
				return fmt.Errorf("keep image of %q: %d copies failed", app, res.Failed)
			}
			return nil
		},
	})
}
