package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/attention"
	"github.com/glincker/levelrail/internal/diskguard"
	"github.com/glincker/levelrail/internal/failure"
)

const (
	// defaultFailedWindow mirrors the server's default window of /deploys/failed.
	defaultFailedWindow = 24 * time.Hour
	// newAttemptPolls bounds the wait for a rebuild to record its attempt.
	newAttemptPolls = 10
	// outageStopAfter is how many retries in a row must hit one cause before the rest are left alone.
	outageStopAfter = 2
)

// outageCodes are the causes one outage explains; anything else needs --code.
var outageCodes = []string{
	failure.CodeRegistryRateLimited, failure.CodeRegistryPushFailed,
	failure.CodeGitHostUnreachable, failure.CodeDockerUnreachable,
}

var diskCodes = []string{failure.CodeDiskFull, failure.CodeNodeOutOfRoom}

type retryFailedFlags struct {
	retry, yes, dryRun bool
	code               string
	timeout, poll      time.Duration
}

func (f *retryFailedFlags) register(fs *flag.FlagSet) {
	// ref: 4d152aab9aea
	fs.BoolVar(&f.retry, "retry", false, "retry the deploys an outage broke, one at a time")
	fs.StringVar(&f.code, "code", "", "with --retry: retry only this failure code")
	fs.BoolVar(&f.dryRun, "dry-run", false, "with --retry: show the plan and change nothing")
	fs.BoolVar(&f.yes, "yes", false, "with --retry: run the plan without asking")
	fs.DurationVar(&f.timeout, "timeout", 10*time.Minute, "with --retry: how long to wait for each deploy")
	fs.DurationVar(&f.poll, "poll-interval", opWaitPollInterval, "with --retry: how often to re-check")
}

func (f retryFailedFlags) validate() error {
	if !f.retry && (f.yes || f.dryRun || f.code != "") {
		return newValidationError("--code, --dry-run and --yes need --retry")
	}
	if f.timeout <= 0 || f.poll <= 0 {
		return newValidationError("--timeout and --poll-interval must be positive")
	}
	return nil
}

func (f retryFailedFlags) wants(code string) bool {
	if f.code != "" {
		return code == f.code
	}
	return slices.Contains(outageCodes, code)
}

// rebuildSources are the failed builds that building the branch again repeats.
var rebuildSources = []string{"webhook", "manual", "poll", "schedule", "pr_comment"}

// failedRetry is one row of the confirmed plan; the old values are re-checked before it runs.
type failedRetry struct {
	app, code, imageNow, image, deployID, branch, commit string
	rebuild                                              bool
}

type failedRetryPlan struct {
	run []failedRetry
	// left are reported and never retried.
	left []actionResult
}

func (p *failedRetryPlan) leave(app, status, detail, next string) {
	p.left = append(p.left, actionResult{ID: app, Status: status, Detail: detail, Next: next})
}

type retryPlanner struct {
	c         *Client
	prog      string
	f         retryFailedFlags
	protected map[string]bool // environment id
}

// inspect reads one app and either adds it to the plan or says why it is left alone.
func (r retryPlanner) inspect(ctx context.Context, p *failedRetryPlan, app, listedID string) {
	arg := attention.ShellArg(app)
	diagnose := r.prog + " apps diagnose " + arg
	a, logged, err := latestFailure(ctx, r.c, app)
	if err != nil {
		p.leave(app, redeployNotChecked, err.Error(), diagnose)
		return
	}
	if listedID != "" && a.ID != listedID {
		p.leave(app, redeploySkipped, "a newer deploy exists", r.prog+" apps deploys list "+arg)
		return
	}
	code := ""
	if logged != "" {
		code = a.ControlPlaneCause
	}
	if code == "" || !r.f.wants(code) {
		if listedID == "" {
			return
		}
		detail := "not an outage cause: " + orDash(logged)
		if r.f.code != "" {
			detail = "failed for another cause: " + orDash(logged)
		}
		if code == "" && r.f.wants(logged) {
			detail = "only the log suggests " + logged + ", the control plane's own error does not"
		}
		p.leave(app, redeploySkipped, detail, diagnose)
		return
	}
	cur, err := r.c.GetApp(ctx, app)
	if err != nil {
		p.leave(app, redeployNotChecked, err.Error(), diagnose)
		return
	}
	if cur.Suspended {
		p.leave(app, redeploySkipped, "the app is stopped", r.prog+" apps start "+arg)
		return
	}
	if r.protected[cur.EnvironmentID] {
		p.leave(app, redeploySkipped, "the app is in a protected environment", r.prog+" apps deploys show "+arg)
		return
	}
	prot, err := r.c.GetAppProtection(ctx, app)
	var apiErr *apiclient.APIError
	if err != nil && (!errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusNotFound) {
		p.leave(app, redeployNotChecked, "could not read protection: "+err.Error(), diagnose)
		return
	}
	if prot.Protected {
		p.leave(app, redeploySkipped, "the app is protected", r.prog+" apps deploys show "+arg)
		return
	}
	if a.Source == "compose" {
		p.leave(app, redeploySkipped, "a compose deploy is redeployed as a whole", r.prog+" compose redeploy "+arg)
		return
	}
	row := failedRetry{app: app, code: code, imageNow: desiredImage(cur), image: a.Image, deployID: a.ID, branch: a.Branch, commit: a.CommitSHA}
	// A failed build left no image to run; a failed rollout or image deploy did.
	row.rebuild = a.Source != "image" && storedDeployStatus(a) != "succeeded"
	if row.rebuild && (!slices.Contains(rebuildSources, a.Source) || a.Branch == "") {
		p.leave(app, redeploySkipped, "a "+orDash(a.Source)+" build cannot be repeated from a branch", diagnose)
		return
	}
	if !row.rebuild {
		if row.image == "" {
			p.leave(app, redeploySkipped, "the failed deploy has no image to run", diagnose)
			return
		}
		if cur.PendingImage != "" && cur.PendingImage != row.image {
			p.leave(app, redeploySkipped, "the app is now rolling out another image", r.prog+" apps status "+arg)
			return
		}
	}
	p.run = append(p.run, row)
}

func buildRetryPlan(ctx context.Context, c *Client, prog string, f retryFailedFlags, since string, failed []failedDeployResource) (failedRetryPlan, error) {
	var p failedRetryPlan
	envs, err := c.ListAllEnvironments(ctx)
	if err != nil {
		return p, fmt.Errorf("list environments to find protected ones: %w", err)
	}
	r := retryPlanner{c: c, prog: prog, f: f, protected: map[string]bool{}}
	for _, e := range envs {
		if e.Protected {
			r.protected[e.ID] = true
		}
	}
	listed := map[string]bool{}
	for _, d := range failed {
		listed[d.ServiceName] = true
		r.inspect(ctx, &p, d.ServiceName, d.ID)
	}
	// A pull that failed during rollout is not in the failed list, so unhealthy apps are read one by one.
	statuses, err := c.ListAppStatuses(ctx)
	if err != nil {
		return p, fmt.Errorf("list apps: %w", err)
	}
	window := defaultFailedWindow
	if since != "" {
		window, _ = time.ParseDuration(since)
	}
	oldest := time.Now().Add(-window)
	for _, s := range statuses {
		if listed[s.Name] || s.Status.Variant != "destructive" {
			continue
		}
		a, _, err := latestFailure(ctx, c, s.Name)
		if err != nil {
			p.leave(s.Name, redeployNotChecked, err.Error(), prog+" apps diagnose "+attention.ShellArg(s.Name))
			continue
		}
		if a.ControlPlaneCause != "" && f.wants(a.ControlPlaneCause) && a.StartedAt.After(oldest) {
			r.inspect(ctx, &p, s.Name, a.ID)
		}
	}
	// Grouped by cause, in the order the causes first appear.
	var order []string
	for _, row := range p.run {
		if !slices.Contains(order, row.code) {
			order = append(order, row.code)
		}
	}
	slices.SortStableFunc(p.run, func(a, b failedRetry) int { return slices.Index(order, a.code) - slices.Index(order, b.code) })
	return p, nil
}

func (p failedRetryPlan) print(w io.Writer) {
	_, _ = fmt.Fprintf(w, "%d deploy(s) to retry\n", len(p.run))
	code := ""
	for _, r := range p.run {
		if r.code != code {
			code = r.code
			_, _ = fmt.Fprintf(w, "cause %s:\n", code)
		}
		if r.rebuild {
			_, _ = fmt.Fprintf(w, "  %s\n    image now: %s\n    failed commit: %s\n    rebuild:   head of branch %s, which can be newer than that commit\n",
				r.app, orDash(r.imageNow), orDash(r.commit), r.branch)
			continue
		}
		_, _ = fmt.Fprintf(w, "  %s\n    image now:    %s\n    image to run: %s\n", r.app, orDash(r.imageNow), r.image)
	}
	for _, r := range p.left {
		_, _ = fmt.Fprintf(w, "%s: %s: %s\n    next: %s\n", r.ID, r.Status, r.Detail, r.Next)
	}
}

// printDiskRoom shows the space left before a disk cause is retried; nothing is cleaned here.
func printDiskRoom(ctx context.Context, c *Client, prog string, w io.Writer) {
	cleanup := prog + " nodes autopilot run --dry-run"
	d, err := c.GetDiskResilience(ctx)
	if err != nil {
		_, _ = fmt.Fprintf(w, "free space could not be read: %v\n", err)
		return
	}
	for _, v := range d.Volumes {
		_, _ = fmt.Fprintf(w, "%s volume: %s free of %s (%s)\n", v.Name, humanBytes(v.FreeBytes), humanBytes(v.TotalBytes), v.Level)
	}
	_, _ = fmt.Fprintln(w, "this reading is the control plane server only")
	if d.Refusing || d.Worst == diskguard.LevelLow || d.Worst == diskguard.LevelCritical {
		_, _ = fmt.Fprintf(w, "the disk is still short, see what a cleanup would free: %s\n", cleanup)
	}
}

// retryFailedDeploys shows the plan, asks, then retries one deploy at a time and waits for each.
func retryFailedDeploys(ctx context.Context, c *Client, prog, since string, f retryFailedFlags, failed []failedDeployResource, stderr io.Writer) ([]actionResult, error) {
	if slices.Contains(diskCodes, f.code) {
		printDiskRoom(ctx, c, prog, stderr)
	}
	plan, err := buildRetryPlan(ctx, c, prog, f, since, failed)
	if err != nil {
		return nil, err
	}
	plan.print(stderr)
	results := plan.left
	if f.dryRun {
		for _, r := range plan.run {
			results = append(results, actionResult{ID: r.app, Status: actionDryRun, Detail: "nothing changed"})
		}
		return results, nil
	}
	if len(plan.run) == 0 {
		return results, nil
	}
	if err := confirmAction(stdinSource, stderr, fmt.Sprintf("retry %d deploy(s)", len(plan.run)), f.yes, "--yes"); err != nil {
		return nil, err
	}
	last, streak := "", 0
	for _, row := range plan.run {
		if streak >= outageStopAfter {
			results = append(results, actionResult{ID: row.app, Status: redeploySkipped,
				Detail: "not tried: the last retries both failed with " + last + ", the outage is not over", Next: prog + " apps deploys failed --retry"})
			continue
		}
		res, failedWith := retryOneFailed(ctx, c, prog, f, row)
		_, _ = fmt.Fprintf(stderr, "%s: %s: %s\n", res.ID, res.Status, res.Detail)
		results = append(results, res)
		switch {
		case !slices.Contains(outageCodes, failedWith) && !slices.Contains(diskCodes, failedWith):
			last, streak = "", 0
		case failedWith == last:
			streak++
		default:
			last, streak = failedWith, 1
		}
	}
	return results, nil
}

// retryOneFailed retries only what the plan showed. The second value is the cause when it failed again.
func retryOneFailed(ctx context.Context, c *Client, prog string, f retryFailedFlags, row failedRetry) (actionResult, string) {
	arg := attention.ShellArg(row.app)
	next := prog + " apps diagnose " + arg
	result := func(status, detail, nextCmd string) actionResult {
		return actionResult{ID: row.app, Status: status, Detail: detail, Next: nextCmd}
	}
	now, err := c.GetDeploy(ctx, row.app, "latest")
	if err != nil {
		return result(redeployFailed, err.Error(), next), ""
	}
	cur, err := c.GetApp(ctx, row.app)
	if err != nil {
		return result(redeployFailed, err.Error(), next), ""
	}
	if now.ID != row.deployID || desiredImage(cur) != row.imageNow || cur.Suspended {
		return result(redeploySkipped, "it changed since the plan was shown", next), ""
	}

	var id string
	if row.rebuild {
		msg, err := c.RetryBuild(ctx, row.app, row.deployID)
		if err != nil {
			return result(redeployFailed, err.Error(), next), causeOfNewAttempt(ctx, c, row)
		}
		if id = newAttemptID(ctx, c, row, f.poll); id == "" {
			return result(actionPending, strings.TrimSpace("accepted, no new deploy recorded yet. "+msg), prog+" apps deploys list "+arg), ""
		}
	} else {
		res, err := c.DeployApp(ctx, row.app, row.image, false)
		if refused, ok := protectedEnvironmentError(err); ok {
			return result(redeploySkipped, refused.Message, prog+" apps deploy "+arg+" --image "+attention.ShellArg(row.image)+" --confirm"), ""
		}
		if err != nil {
			return result(redeployFailed, err.Error(), next), causeOfNewAttempt(ctx, c, row)
		}
		if a := res.PendingApproval; a != nil {
			return result(actionPending, "waiting for a second person to approve, nothing deployed yet", prog+" deploy-approvals get "+attention.ShellArg(a.ID)), ""
		}
		if id = res.DeployID; id == "" {
			return result(actionStarted, "deploy started", prog+" apps status "+arg), ""
		}
	}

	wait := prog + " apps deploys wait " + arg + " " + attention.ShellArg(id)
	w, err := c.WaitForDeploy(ctx, row.app, id, apiclient.WaitOptions{Interval: f.poll, Window: f.timeout})
	switch {
	case err != nil:
		return result(redeployNotChecked, "deploy "+id+" started, could not follow it: "+err.Error(), wait), ""
	case !w.Done:
		return result(actionStarted, "deploy "+id+" is still running", wait), ""
	case w.Deploy.Outcome == apiclient.DeployOutcomeHealthy:
		return result(actionDone, "deploy "+id+" is healthy", ""), ""
	case w.Deploy.Outcome == "blocked":
		return result(actionPending, "deploy "+id+" is held: "+orDash(w.Deploy.OutcomeReason), wait), ""
	case w.Deploy.Outcome == "superseded":
		return result(redeploySkipped, "a newer deploy replaced "+id, next), ""
	}
	shown := ""
	if w.Deploy.Failure != nil {
		shown = w.Deploy.Failure.Code
	}
	return result(redeployFailed, "deploy "+id+" "+w.Deploy.Outcome+": "+orDash(shown), next), w.Deploy.ControlPlaneCause
}

// causeOfNewAttempt is the cause of the deploy a refused call recorded; a bare call error proves no outage.
func causeOfNewAttempt(ctx context.Context, c *Client, row failedRetry) string {
	d, err := c.GetDeploy(ctx, row.app, "latest")
	if err != nil || d.ID == row.deployID {
		return ""
	}
	return d.ControlPlaneCause
}

// newAttemptID finds the deploy the rebuild recorded, never the previous one.
func newAttemptID(ctx context.Context, c *Client, row failedRetry, poll time.Duration) string {
	for i := range newAttemptPolls {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ""
			case <-time.After(poll):
			}
		}
		d, err := c.GetDeploy(ctx, row.app, "latest")
		if err == nil && d.ID != row.deployID && d.Source == "manual" {
			return d.ID
		}
	}
	return ""
}

// retryHint is the command the plain list prints when an outage cause is in it.
func retryHint(prog string, failed []failedDeployResource) string {
	n := 0
	for _, f := range failed {
		if f.Failure != nil && slices.Contains(outageCodes, f.Failure.Code) {
			n++
		}
	}
	if n == 0 {
		return ""
	}
	return fmt.Sprintf("%d failed from an outage cause. See the retry plan: %s apps deploys failed --retry --dry-run", n, prog)
}
