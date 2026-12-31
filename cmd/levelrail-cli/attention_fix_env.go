package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/attention"
)

// attentionApplyEnv restarts an app whose saved changes are not live yet. Only
// counts are printed, never key names or values.
func attentionApplyEnv(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: a0ba91188081
	app := it.Params["app"]
	if app == "" {
		return nil, nil, missingParam(it, "app")
	}
	pending, err := c.GetPendingChanges(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("read pending changes of %q: %w", app, err)
	}
	if !pending.Pending {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "nothing is pending, " + app + " already runs the saved settings"})
	}
	plan := "restart app " + app + " to apply its saved changes:"
	for _, ch := range pending.Changes {
		plan += fmt.Sprintf(" %s (%d keys)", ch.Kind, len(ch.Keys))
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan: plan, question: "Restart this app", refusal: "re-run with --yes to restart the app",
		status: actionStarted, detail: "restart started", next: prog + " apps status " + attention.ShellArg(app),
		run: func() error {
			if _, err := c.ApplyPendingChanges(ctx, app); err != nil {
				return fmt.Errorf("apply pending changes of %q: %w", app, err)
			}
			return nil
		},
	})
}

func missingParam(it attention.Item, name string) error {
	return newValidationError("the item %s carries no %s, so nothing was run; open it in the dashboard", it.ID, name)
}
