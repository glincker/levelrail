package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/attention"
)

const (
	kindPipelineFailed      = "pipeline_failed"
	kindServiceBackupFailed = "service_backup_failed"
	kindStackSyncFailed     = "stack_sync_failed"
	kindStackSyncPending    = "stack_sync_pending"
	kindPluginSourceFailing = "plugin_source_failing"
)

func attentionRerunPipeline(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 377e31d2d445
	app, run := it.Params["name"], it.Params["runId"]
	if app == "" || run == "" {
		return nil, nil, missingParam(it, "name and runId")
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "run pipeline run " + run + " of " + app + " again",
		question: "Run this pipeline again", refusal: "re-run with --yes to run the pipeline again",
		status: actionStarted, detail: "pipeline run started", next: prog + " attention",
		run: func() error {
			if _, err := c.RerunPipelineRun(ctx, app, run); err != nil {
				return fmt.Errorf("rerun pipeline of %q: %w", app, err)
			}
			return nil
		},
	})
}

// attentionServiceBackup backs up a compose database or a mail server. An empty
// target lets the server use the schedule's own.
func attentionServiceBackup(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	source, app, service := it.Params["source"], it.Params["app"], it.Params["service"]
	if app == "" {
		return nil, nil, missingParam(it, "app")
	}
	var plan string
	var run func() error
	switch {
	case source == "mail":
		plan = "back up mail server " + app
		run = func() error {
			_, err := c.RunMailBackup(ctx, app)
			return err
		}
	case source == "compose" && service != "":
		plan = "back up database " + service + " of " + app
		run = func() error {
			_, err := c.TriggerComposeDBBackup(ctx, app, service, f.target)
			return err
		}
	default:
		return nil, nil, missingParam(it, "source and service")
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan: plan, question: "Start this backup", refusal: "re-run with --yes to start the backup",
		status: actionStarted, detail: "backup started", next: prog + " attention",
		run: func() error {
			if err := run(); err != nil {
				return fmt.Errorf("start backup of %q: %w", app, err)
			}
			return nil
		},
	})
}

// attentionRefreshStack reads Git again. A refresh also applies when apply is
// on, so that stack is left alone: this command never applies a plan.
func attentionRefreshStack(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	stack := it.Params["stack"]
	if stack == "" {
		return nil, nil, missingParam(it, "stack")
	}
	info, _, err := c.GetStackSync(ctx, stack)
	if err != nil {
		return nil, nil, fmt.Errorf("read git sync of stack %q: %w", stack, err)
	}
	next := prog + " stack sync status " + attention.ShellArg(stack)
	if info.Config == nil || info.Config.Apply {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "a refresh of this stack would also apply, so nothing was run", Next: next})
	}
	if st := info.Status; st != nil && st.Pending {
		_, _ = fmt.Fprintf(stderr, "pending plan, not applied: %d to create, %d to update, %d to delete\n", st.Counts["create"], st.Counts["update"], st.Counts["delete"])
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "read stack " + stack + " from Git again, nothing is applied",
		question: "Check this stack again", refusal: "re-run with --yes to check the stack again",
		status: actionDone, detail: "stack checked, nothing was applied", next: next,
		run: func() error {
			if _, _, err := c.RefreshStackSync(ctx, stack); err != nil {
				return fmt.Errorf("refresh git sync of stack %q: %w", stack, err)
			}
			return nil
		},
	})
}

func attentionRefreshPluginSource(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	source := it.Params["source_id"]
	if source == "" {
		return nil, nil, missingParam(it, "source_id")
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "refresh plugin source " + source,
		question: "Refresh this plugin source", refusal: "re-run with --yes to refresh the plugin source",
		status: actionDone, detail: "plugin source refreshed", next: prog + " attention",
		run: func() error {
			if _, err := c.RefreshMarketplace(ctx, source); err != nil {
				return fmt.Errorf("refresh plugin source %q: %w", source, err)
			}
			return nil
		},
	})
}
