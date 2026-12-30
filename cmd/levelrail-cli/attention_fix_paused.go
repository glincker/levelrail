package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/attention"
)

// Each of these may be paused on purpose, so all of them need a yes.

func attentionResumeMonitor(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 10ae0935f0ad
	id := it.Params["monitor_id"]
	if id == "" {
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "resume monitor " + it.Params["name"],
		question: "Resume this monitor", refusal: "re-run with --yes to resume the monitor",
		status: actionDone, detail: "monitor resumed", next: prog + " monitors results " + attention.ShellArg(id),
		run: func() error {
			if _, err := c.SetMonitorEnabled(ctx, id, true); err != nil {
				return fmt.Errorf("resume monitor %q: %w", id, err)
			}
			return nil
		},
	})
}

func attentionResumeBackup(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app, database := it.Params["app"], it.Params["database"]
	var what, next string
	var resume func() error
	switch source := it.Params["source"]; {
	case source == "database" && database != "":
		what = "database " + database
		next = prog + " backups list " + attention.ShellArg(database)
		resume = func() error {
			_, err := c.PauseBackupSchedule(ctx, database, false)
			return err
		}
	case source == "volume" && app != "" && it.Params["volume"] != "":
		volume := it.Params["volume"]
		what = "volume " + app + "/" + volume
		next = prog + " app-volume-backups list " + attention.ShellArg(app) + " " + attention.ShellArg(volume)
		resume = func() error {
			_, err := c.PauseVolumeBackupSchedule(ctx, app, volume, false)
			return err
		}
	case source == "compose" && app != "" && it.Params["service"] != "":
		service := it.Params["service"]
		what = "service " + app + "/" + service
		next = prog + " apps backups runs " + attention.ShellArg(app) + " " + attention.ShellArg(service)
		resume = func() error {
			_, err := c.PauseComposeDBBackupSchedule(ctx, app, service, false)
			return err
		}
	default:
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "resume the backup schedule of " + what,
		question: "Resume this backup schedule", refusal: "re-run with --yes to resume the backup schedule",
		status: actionDone, detail: "backup schedule resumed", next: next,
		run: func() error {
			if err := resume(); err != nil {
				return fmt.Errorf("resume the backup schedule of %s: %w", what, err)
			}
			return nil
		},
	})
}

func attentionEnableTask(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app, id := it.Params["app"], it.Params["task_id"]
	if app == "" || id == "" {
		return noAttentionFix(it, it.Command)
	}
	if it.Params["can_enable"] == "false" {
		return nil, nil, newValidationError("enabling a scheduled task of app %q needs the root ability", app)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     fmt.Sprintf("enable scheduled task %s of app %s", it.Params["name"], app),
		question: "Enable this task", refusal: "re-run with --yes to enable the task",
		status: actionDone, detail: "task enabled", next: prog + " jobs logs " + attention.ShellArg(app) + " " + attention.ShellArg(id),
		run: func() error {
			if _, err := c.SetJobEnabled(ctx, app, id, true); err != nil {
				return fmt.Errorf("enable task of %q: %w", app, err)
			}
			return nil
		},
	})
}
