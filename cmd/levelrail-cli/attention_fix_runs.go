package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

// typedDatabaseConfirm asks for the database name on a terminal; --yes never replaces it.
func typedDatabaseConfirm(f attentionFixFlags, stderr io.Writer, database, warning, refusal string) error {
	// ref: 80e9f1ec8b1c
	if !f.ask || !terminalCanAnswer() {
		return newValidationError("%s", refusal)
	}
	return confirmDatabaseName(database, "", warning, stdinSource, stderr)
}

// attentionRunSchedule repeats the actions the dashboard offers; deploys and rebuilds stay manual.
func attentionRunSchedule(ctx context.Context, c *Client, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app, source := it.Params["app"], it.Params["source"]
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	call := oneCall{status: actionStarted, detail: source + " of " + app + " started"}
	var run func() error
	switch source {
	case "image_update":
		call.plan = "check the registry for a newer image of " + app + ", nothing is deployed"
		call.status, call.detail = actionDone, "image of "+app+" checked"
		run = func() error {
			_, err := c.CheckImageAutoUpdate(ctx, app, false)
			return err
		}
	case "restart", "stop":
		call.plan = source + " " + app
		call.question = fmt.Sprintf("Run the missed %s of %s now", source, app)
		call.refusal = call.question + ": pass --yes"
		power := c.RestartApp
		if source == "stop" {
			power = c.StopApp
		}
		run = func() error {
			_, err := power(ctx, app)
			return err
		}
	case "start":
		call.plan = "start " + app
		run = func() error {
			_, err := c.StartApp(ctx, app)
			return err
		}
	default:
		return noAttentionFix(it, it.Command)
	}
	call.run = func() error {
		if err := run(); err != nil {
			return fmt.Errorf("run %s of %q: %w", source, app, err)
		}
		return nil
	}
	return applyOneCall(stderr, it, f, call)
}

func attentionRunSQLSchedule(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	db, id := it.Params["database"], it.Params["schedule_id"]
	if db == "" || id == "" {
		return noAttentionFix(it, it.Command)
	}
	schedules, err := c.ListSQLSchedules(ctx, db)
	if err != nil {
		return nil, nil, fmt.Errorf("list scheduled SQL of %q: %w", db, err)
	}
	var s *apiclient.SQLSchedule
	for i := range schedules {
		if schedules[i].ID == id {
			s = &schedules[i]
		}
	}
	if s == nil {
		return nil, nil, newValidationError("database %q has no scheduled SQL %q", db, id)
	}
	next := prog + " databases sql-schedules runs " + attention.ShellArg(db) + " " + attention.ShellArg(id)
	last := ""
	if s.LastRun != nil {
		last = s.LastRun.Status
	}
	// A change whose result is unknown is read first, as in the console.
	if last == "running" || (s.Writes && !s.Enabled && (last == "unknown" || last == "interrupted")) {
		return noAttentionFix(it, next)
	}
	call := oneCall{
		plan:   "run scheduled SQL " + oneLine(s.Name, 60) + " of database " + db + " now",
		status: actionStarted, detail: "run started", next: next,
	}
	confirm := ""
	if s.Writes {
		confirm = db
		call.plan += ", it changes data:\n" + safeTerminalText(s.SQL)
	}
	call.run = func() error {
		if s.Writes {
			if err := typedDatabaseConfirm(f, stderr, db, "This statement changes data in "+db+".",
				fmt.Sprintf("this changes data in %q: run \"%s databases sql-schedules run %s %s --confirm %s\"",
					db, prog, attention.ShellArg(db), attention.ShellArg(id), attention.ShellArg(db))); err != nil {
				return err
			}
		}
		if _, err := c.RunSQLSchedule(ctx, db, id, apiclient.RunSQLScheduleRequest{Confirm: confirm}); err != nil {
			if sqlRunMayHaveStarted(err) {
				_, _ = fmt.Fprintf(stderr, "the statement may have started; look at \"%s\" before you run it again\n", next)
			}
			return fmt.Errorf("run scheduled SQL %q on database %q: %w", id, db, err)
		}
		return nil
	}
	return applyOneCall(stderr, it, f, call)
}

func attentionSyncPipelines(ctx context.Context, c *Client, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["app"]
	if app == "" {
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "sync the pipelines of " + app + " from its repository",
		status: actionDone, detail: "pipelines of " + app + " synced",
		run: func() error {
			if _, err := c.RunPipelineSync(ctx, app); err != nil {
				return fmt.Errorf("sync pipelines for app %q: %w", app, err)
			}
			return nil
		},
	})
}

func attentionSweepBucket(ctx context.Context, c *Client, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	id := it.Params["bucket_id"]
	if id == "" {
		return noAttentionFix(it, it.Command)
	}
	question := "Delete the files of bucket " + it.Subject + " that its expiry rule has aged out"
	return applyOneCall(stderr, it, f, oneCall{
		plan:     "run the expiry rule of bucket " + it.Subject + " now, this deletes files",
		question: question, refusal: question + ": pass --yes",
		status: actionDone, detail: "expiry of bucket " + it.Subject + " ran",
		run: func() error {
			res, err := c.RunBucketLifecycle(ctx, id)
			if err != nil {
				return fmt.Errorf("sweep bucket %q: %w", id, err)
			}
			_, _ = fmt.Fprintf(stderr, "removed %d files (%d bytes)\n", res.Deleted, res.Bytes)
			return nil
		},
	})
}

func attentionVerifyBackup(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	db, id := it.Params["database"], it.Params["history_id"]
	if db == "" || id == "" {
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "verify backup " + id + " of database " + db + " again",
		status: actionStarted, detail: "verification of backup " + id + " started",
		next: prog + " backups list " + attention.ShellArg(db),
		run: func() error {
			if _, err := c.VerifyBackup(ctx, db, id); err != nil {
				return fmt.Errorf("verify backup %q of %q: %w", id, db, err)
			}
			return nil
		},
	})
}

// attentionRehearse starts a recovery rehearsal; one that only missed a target would miss it again.
func attentionRehearse(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	if state := it.Params["state"]; state != "failed" && state != "stale" {
		return noAttentionFix(it, it.Command)
	}
	return applyOneCall(stderr, it, f, oneCall{
		plan:   "start a recovery rehearsal",
		status: actionStarted, detail: "a recovery rehearsal is running",
		next: prog + " control-plane gameday --last",
		run: func() error {
			_, err := c.StartGameDay(ctx)
			var apiErr *apiclient.APIError
			if err == nil || (errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusConflict) {
				return nil
			}
			return fmt.Errorf("start recovery rehearsal: %w", err)
		},
	})
}
