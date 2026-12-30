package main

import (
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
)

func attentionResendWebhook(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	// ref: 1a46f454f1b7
	bucket, id := it.Params["bucket_id"], it.Params["webhook_id"]
	if bucket == "" || id == "" {
		return noAttentionFix(it, it.Command)
	}
	_, _ = fmt.Fprintf(stderr, "resend the failed deliveries of webhook %s of bucket %s\n", id, bucket)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	res, err := c.ResendFailedBucketWebhook(ctx, bucket, id)
	if err != nil {
		return nil, nil, fmt.Errorf("resend the failed deliveries of webhook %q: %w", id, err)
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted,
		Detail: fmt.Sprintf("%d failed deliveries queued again", res.Queued), Next: prog + " attention"})
}

// sleepFailedAction reads which action failed from a schedule's last result, "" when unknown.
func sleepFailedAction(lastResult string) string {
	fields := strings.Fields(strings.TrimPrefix(lastResult, "run now: "))
	if len(fields) == 0 {
		return ""
	}
	action, _, _ := strings.Cut(fields[0], ":")
	if action != "sleep" && action != "wake" {
		return ""
	}
	return action
}

func attentionRunSleepSchedule(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	id := it.Params["schedule_id"]
	if id == "" {
		return noAttentionFix(it, it.Command)
	}
	schedules, err := c.ListSleepSchedules(ctx)
	if err != nil {
		return nil, nil, fmt.Errorf("list sleep schedules: %w", err)
	}
	i := slices.IndexFunc(schedules, func(s apiclient.SleepSchedule) bool { return s.ID == id })
	if i < 0 {
		return nil, nil, newValidationError("sleep schedule %q no longer exists", id)
	}
	s := schedules[i]
	action := sleepFailedAction(s.LastResult)
	if action == "" {
		return noAttentionFix(it, prog+" sleep schedule list")
	}
	_, _ = fmt.Fprintf(stderr, "run sleep schedule %s now: %s its apps and databases\n", s.Name, action)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Run this schedule", newValidationError("re-run with --yes to %s the schedule's targets", action)); err != nil {
			return nil, nil, err
		}
	}
	run, err := c.RunSleepSchedule(ctx, id, action)
	if err != nil {
		return nil, nil, fmt.Errorf("run sleep schedule %q: %w", s.Name, err)
	}
	var left []string
	for _, item := range run.Plan.Items {
		if item.Status != "done" && item.Status != "skipped" {
			left = append(left, item.Name+" "+item.Status)
		}
	}
	if len(left) > 0 {
		return nil, nil, fmt.Errorf("run sleep schedule %q: %s", s.Name, strings.Join(left, ", "))
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionDone, Detail: action + " run finished", Next: prog + " sleep schedule list"})
}

// releaseLiveAt is when the release last went live, zero when unknown.
func releaseLiveAt(r apiclient.RollbackTargetResource) time.Time {
	if r.LastLiveAt != nil {
		return *r.LastLiveAt
	}
	if r.DeployedAt != nil {
		return *r.DeployedAt
	}
	return time.Time{}
}

// previousRelease is the usable release live most recently before the live one, as the dashboard picks it.
func previousRelease(targets []apiclient.RollbackTargetResource) (apiclient.RollbackTargetResource, bool) {
	var liveSince time.Time
	for _, r := range targets {
		if !r.Live {
			continue
		}
		at := releaseLiveAt(r)
		if at.IsZero() {
			return apiclient.RollbackTargetResource{}, false
		}
		if at.After(liveSince) {
			liveSince = at
		}
	}
	var best apiclient.RollbackTargetResource
	found := false
	for _, r := range targets {
		at := releaseLiveAt(r)
		if r.Live || r.State == "gone" || (r.Present != nil && !*r.Present) || at.IsZero() || !at.Before(liveSince) {
			continue
		}
		if !found || at.After(releaseLiveAt(best)) {
			best, found = r, true
		}
	}
	return best, found
}

func attentionRollbackErrors(ctx context.Context, c *Client, prog string, stderr io.Writer, it attention.Item, f attentionFixFlags) (any, func(io.Writer), error) {
	app := it.Params["name"]
	if app == "" {
		app = it.Subject
	}
	targets, err := c.ListRollbackTargets(ctx, app)
	if err != nil {
		return nil, nil, fmt.Errorf("list rollback targets of %q: %w", app, err)
	}
	prev, ok := previousRelease(targets)
	if !ok {
		return nil, nil, newValidationError("%s has no earlier release to roll back to", app)
	}
	_, _ = fmt.Fprintf(stderr, "roll app %s back to release %s (%s)\n", app, prev.DeployID, prev.Image)
	if f.dryRun {
		return actionOutput(actionResult{ID: it.ID, Status: actionDryRun, Detail: "nothing changed"})
	}
	if !f.yes {
		if err := askOrRefuse(f.ask, stderr, "Roll back", newValidationError("re-run with --yes to roll back %s", app)); err != nil {
			return nil, nil, err
		}
	}
	// --yes does not confirm a protected environment, that is asked on its own.
	res, err := confirmProtectedEnvironment(false, stdinSource, stderr, func(confirm bool) (deployTriggerResult, error) {
		return c.RollbackToDeploy(ctx, app, prev.DeployID, apiclient.RollbackToRequest{Confirm: confirm})
	})
	if err != nil {
		return nil, nil, fmt.Errorf("roll back %q: %w", app, err)
	}
	next := prog + " apps deploys " + attention.ShellArg(app)
	if res.PendingApproval != nil {
		return actionOutput(actionResult{ID: it.ID, Status: actionNone, Detail: "the rollback waits for approval " + res.PendingApproval.ID,
			Next: prog + " deploy-approvals list --service " + attention.ShellArg(app)})
	}
	return actionOutput(actionResult{ID: it.ID, Status: actionStarted, Detail: "rollback to " + prev.DeployID + " started", Next: next})
}
