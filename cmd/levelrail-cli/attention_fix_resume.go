package main

import (
	"context"
	"fmt"
	"io"

	"github.com/glincker/levelrail/internal/attention"
)

// oneCall is a fix that is a single write, the same one the dashboard button makes.
type oneCall struct {
	plan string
	// question is set when the thing may be stopped on purpose, so it needs a yes.
	question, refusal string
	status, detail    string
	next              string
	run               func() error
}

func applyOneCall(stderr io.Writer, it attention.Item, f attentionFixFlags, call oneCall) (any, func(io.Writer), error) {
	// ref: b9fac82eee77
	_, _ = fmt.Fprintln(termWriter(stderr), call.plan)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if call.question != "" && !f.yes {
		if err := askOrRefuse(f.ask, stderr, call.question, newValidationError("%s", call.refusal)); err != nil {
			return nil, nil, err
		}
	}
	if err := call.run(); err != nil {
		return nil, nil, err
	}
	return actionOutput(actionResult{ID: it.ID, Status: call.status, Detail: call.detail, Next: call.next})
}

func attentionResumeQueue(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	q, err := c.GetBuildQueue(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("read the build queue: %w", err)
	}
	plan := "resume the build queue, it is " + q.State
	if q.Actor != "" {
		plan += ", held by " + q.Actor
	}
	if q.Reason != "" {
		plan += " (" + q.Reason + ")"
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan: plan, question: "Resume the build queue", refusal: "re-run with --yes to resume the build queue",
		status: actionDone, detail: "build queue resumed", next: prog + " builds queue",
		run: func() error {
			if _, err := c.SetBuildQueue(ctx, "resume", ""); err != nil {
				return fmt.Errorf("resume the build queue: %w", err)
			}
			return nil
		},
	})
}

func attentionResumeSQLSchedule(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	database, id := it.Params["database"], it.Params["schedule_id"]
	// A change with an unknown result needs its data checked first.
	if database == "" || id == "" || it.Params["reason"] == "unsure" {
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:     fmt.Sprintf("resume scheduled SQL %s on database %s, it runs again from now", it.Params["name"], database),
		question: "Resume this schedule", refusal: "re-run with --yes to resume the schedule",
		status: actionDone, detail: "schedule resumed",
		next: prog + " databases sql-schedules runs " + attention.ShellArg(database) + " " + attention.ShellArg(id),
		run: func() error {
			if _, err := c.ResumeSQLSchedule(ctx, database, id); err != nil {
				return fmt.Errorf("resume scheduled SQL on %q: %w", database, err)
			}
			return nil
		},
	})
}

func attentionRestartPlugin(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	name := it.Params["name"]
	if name == "" {
		name = it.Subject
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan: "restart plugin " + name, question: "Restart this plugin", refusal: "re-run with --yes to restart the plugin",
		status: actionDone, detail: "plugin restarted", next: prog + " attention",
		run: func() error {
			if _, err := c.RestartPlugin(ctx, name); err != nil {
				return fmt.Errorf("restart plugin %q: %w", name, err)
			}
			return nil
		},
	})
}

func attentionResumeStatusWebhook(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "resume status page webhook " + it.Subject,
		status: actionDone, detail: "webhook resumed", next: prog + " attention",
		run: func() error {
			if _, err := c.StatusWebhookAction(ctx, it.Subject, "resume"); err != nil {
				return fmt.Errorf("resume status webhook %q: %w", it.Subject, err)
			}
			return nil
		},
	})
}

func attentionTestChannel(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "send a test message on notification channel " + it.Subject,
		status: actionDone, detail: "test message sent", next: prog + " attention",
		run: func() error {
			if err := c.TestExistingNotificationChannel(ctx, it.Subject); err != nil {
				return fmt.Errorf("test notification channel %q: %w", it.Subject, err)
			}
			return nil
		},
	})
}

func attentionStartExternalApp(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	if app == "" {
		app = it.Subject
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "start external app " + app,
		status: actionStarted, detail: "start requested", next: prog + " external-apps get " + attention.ShellArg(app),
		run: func() error {
			if _, err := c.StartExternalApp(ctx, app); err != nil {
				return fmt.Errorf("start external app %q: %w", app, err)
			}
			return nil
		},
	})
}
