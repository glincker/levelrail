package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// exitDeployNotHealthy is "apps deploys wait" finishing with a deploy that
// failed, was canceled, superseded or blocked.
const exitDeployNotHealthy = 7

type deploysWaitResult struct {
	App      string                          `json:"app"`
	DeployID string                          `json:"deploy_id"`
	Status   string                          `json:"status"`
	Failure  *apiclient.DeployFailure        `json:"failure,omitempty"`
	Deploy   apiclient.DeployAttemptResource `json:"deploy"`
	// CrashLoop is the plain-language crash loop line, set when the failure is a container crash.
	CrashLoop string `json:"crash_loop,omitempty"`
	// URL is the app's public address, set for a healthy deploy.
	URL string `json:"url,omitempty"`
	// WebURL is the deploy's dashboard page.
	WebURL string `json:"web_url,omitempty"`
	// Smoke is the deploy's smoke result, absent when the app has no checks.
	Smoke *apiclient.DeploySmokeResource `json:"smoke,omitempty"`
}

// runAppsDeploysWait implements "apps deploys wait <name> [deploy-id]".
func runAppsDeploysWait(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps deploys wait", "print the final result as JSON to stdout and nothing else", stderr)
	var timeoutStr, pollStr string
	fs.StringVar(&timeoutStr, "timeout", "10m", "give up and exit non-zero after this long")
	fs.StringVar(&pollStr, "poll-interval", "2s", "how often to re-check")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, appsDeploysWaitUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	rest := fs.Args()
	if len(rest) < 1 || len(rest) > 2 {
		_, _ = fmt.Fprintf(stderr, "%s: apps deploys wait requires an app name and an optional deploy id\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	name, deployID := rest[0], "latest"
	implicitLatest := len(rest) == 1
	if len(rest) == 2 {
		deployID = rest[1]
	}
	timeout, err := parseDurationOrZero(timeoutStr)
	if err != nil || timeout <= 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--timeout must be a valid positive duration, got %q", timeoutStr))
	}
	poll, err := parseDurationOrZero(pollStr)
	if err != nil || poll <= 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("--poll-interval must be a valid positive duration, got %q", pollStr))
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	return waitAndReport(prog, client, deployWaitTarget{name: name, deployID: deployID, implicitLatest: implicitLatest, timeout: timeout, poll: poll, offerFix: true}, stdout, stderr, jsonOut, of, lookupEnv)
}

type deployWaitTarget struct {
	name, deployID string
	implicitLatest bool
	timeout, poll  time.Duration
	// offerFix prints a failed deploy's known fix without asking; "apps deploy --wait" makes its own offer.
	offerFix bool
}

// waitAndReport blocks on one deploy and prints the result; "apps deploys wait" and "apps deploy --wait" share it.
func waitAndReport(prog string, client *Client, t deployWaitTarget, stdout, stderr io.Writer, jsonOut bool, of outputFlags, lookupEnv func(string) (string, bool)) int {
	out, waitCode, err := resolveDeployWait(prog, client, t, stderr, lookupEnv)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	writeCIOutputs(client, out, stderr, lookupEnv)
	if code := writeResult(stdout, stderr, of, out, func() { printDeploysWaitHuman(stdout, out, t.timeout.String()) }); code != exitOK {
		return code
	}
	if t.offerFix && waitCode == exitDeployNotHealthy && of.Query == "" && (of.Format == outputTable || of.Format == "") {
		ctx := context.Background()
		if o := findDeployFix(ctx, client, prog, t.name, out.DeployID, out.Status, "", "", nil, out.Failure); o != nil {
			o.run(ctx, client, t.timeout, nil, stdout, stderr, nil)
		}
	}
	return waitCode
}

// resolveDeployWait blocks on one deploy and returns its result and exit code without printing the result.
func resolveDeployWait(prog string, client *Client, t deployWaitTarget, stderr io.Writer, lookupEnv func(string) (string, bool)) (deploysWaitResult, int, error) {
	name, timeout := t.name, t.timeout
	start := time.Now()
	res, err := client.WaitForDeploy(context.Background(), name, t.deployID, apiclient.WaitOptions{Interval: t.poll, Window: timeout, Progress: deployProgress(stderr, name, lookupEnv)})
	if err != nil && !errors.Is(err, context.Canceled) {
		return deploysWaitResult{}, exitCodeForError(err), err
	}

	frozenReason := ""
	if t.implicitLatest && res.Done && res.Deploy.Outcome == apiclient.DeployOutcomeHealthy {
		frozenReason = activeFreezeReason(client, name)
	}
	out := deploysWaitResult{App: name, DeployID: res.Deploy.ID, Status: res.Deploy.Outcome, Failure: res.Deploy.Failure, Deploy: res.Deploy}
	if out.DeployID != "" {
		out.WebURL = deployLink(client, name, out.DeployID)
	}
	if !res.Done {
		out.Status = "timeout"
	}
	if res.Done && out.Failure != nil && out.Failure.Code == failureCodeContainerCrashed {
		conds, _ := client.GetDeployStatus(context.Background(), name)
		out.CrashLoop = crashLoopLine(conds, true)
	}
	if frozenReason != "" {
		out.Status = "blocked"
		_, _ = fmt.Fprintf(stderr, "%s: deploys of %q are frozen (%s), so a deploy you just requested was likely refused; %s is the previous deploy, not a new one. Pass its id to wait on it anyway.\n", prog, name, frozenReason, res.Deploy.ID)
	}
	switch {
	case !res.Done:
		return out, exitDeployTimeout, nil
	case out.Status == apiclient.DeployOutcomeHealthy:
		ctx := context.Background()
		if a, aerr := client.GetApp(ctx, name); aerr == nil {
			out.URL = publicURL(ctx, client, a)
		}
		out.Smoke = deploySmokeResult(ctx, client, name, out.DeployID, timeout-time.Since(start))
		return out, exitOK, nil
	default:
		return out, exitDeployNotHealthy, nil
	}
}

// smokeStateUnreadable is set by the CLI, never by the server.
const smokeStateUnreadable = "unreadable"

// deploySmokeResult waits up to window for the deploy's smoke result. It is
// nil when there is nothing to report.
func deploySmokeResult(ctx context.Context, client *Client, app, deployID string, window time.Duration) *apiclient.DeploySmokeResource {
	res, err := waitDeploySmoke(ctx, client, app, deployID, window)
	if err != nil {
		var apiErr *apiclient.APIError
		// An older server has no smoke endpoint.
		if errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound {
			return nil
		}
		return &apiclient.DeploySmokeResource{DeployID: deployID, State: smokeStateUnreadable}
	}
	switch res.State {
	case "passed", "failed", "skipped", "pending":
		return &res
	}
	return nil
}

const (
	// envDeployWaitProgress spaces the "still waiting" lines; status changes always print.
	envDeployWaitProgress     = "APP_DEPLOY_WAIT_PROGRESS_INTERVAL"
	defaultDeployWaitProgress = 30 * time.Second
)

// deployProgress keeps a CI log moving while a wait blocks, on stderr only.
func deployProgress(w io.Writer, name string, lookupEnv func(string) (string, bool)) func(apiclient.DeployAttemptResource) {
	every := envDurationOr(lookupEnv, envDeployWaitProgress, defaultDeployWaitProgress)
	start := time.Now()
	last, lastAt := "", start
	return func(d apiclient.DeployAttemptResource) {
		// The ended state is the result, which the caller prints.
		if d.Outcome != "" && d.Outcome != apiclient.DeployOutcomeInProgress {
			return
		}
		state := d.Status
		if d.Phase != "" && d.Phase != d.Status {
			state += ", phase " + d.Phase
		}
		if d.WaitReason != "" {
			state += ", " + d.WaitReason
		}
		switch {
		case state != last:
			_, _ = fmt.Fprintf(w, "deploy %s of %q: %s\n", d.ID, name, state)
		case time.Since(lastAt) >= every:
			_, _ = fmt.Fprintf(w, "still waiting on deploy %s of %q after %s: %s\n", d.ID, name, time.Since(start).Round(time.Second), state)
		default:
			return
		}
		last, lastAt = state, time.Now()
	}
}

// deployWaiter is "apps deploy --wait"; nil means return once the deploy is accepted.
type deployWaiter struct {
	prog      string
	client    *Client
	name      string
	timeout   time.Duration
	stdout    io.Writer
	stderr    io.Writer
	jsonOut   bool
	of        outputFlags
	lookupEnv func(string) (string, bool)
	offerFix  bool
}

func (w *deployWaiter) human() bool {
	return w.of.Query == "" && (w.of.Format == outputTable || w.of.Format == "")
}

// wait follows deployID. Machine output carries only this result, so stdout stays one document.
func (w *deployWaiter) wait(deployID string) int {
	return waitAndReport(w.prog, w.client, deployWaitTarget{name: w.name, deployID: deployID, timeout: w.timeout, poll: deployWaitPoll, offerFix: w.offerFix}, w.stdout, w.stderr, w.jsonOut, w.of, w.lookupEnv)
}

// waitNewer waits for the attempt an image deploy creates after priorID, then follows it.
func (w *deployWaiter) waitNewer(priorID string) int {
	id, left, ok := w.awaitNewer(priorID)
	if !ok {
		writeCIOutputs(w.client, deploysWaitResult{App: w.name, Status: "timeout"}, w.stderr, w.lookupEnv)
		return exitDeployTimeout
	}
	next := *w
	next.timeout = left
	return next.wait(id)
}

// awaitNewer polls for an attempt other than priorID and returns it with the time left to follow it.
func (w *deployWaiter) awaitNewer(priorID string) (string, time.Duration, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), w.timeout)
	defer cancel()
	start := time.Now()
	for {
		attempts, _, err := w.client.ListDeployAttemptsPage(ctx, w.name, apiclient.DeployAttemptFilter{Limit: 1})
		if err == nil && len(attempts) > 0 && attempts[0].ID != priorID {
			return attempts[0].ID, max(w.timeout-time.Since(start), time.Second), true
		}
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(w.stderr, "timed out after %s waiting for a new deploy of %q to appear\n", w.timeout, w.name)
			return "", 0, false
		case <-time.After(deployWaitPoll):
		}
	}
}

// accepted prints the trigger result of a source build, then waits on it when asked.
func accepted(w *deployWaiter, stdout, stderr io.Writer, of outputFlags, value any, deployID string, plain func()) int {
	if w == nil {
		return writeResult(stdout, stderr, of, value, plain)
	}
	if w.human() {
		plain()
	}
	return w.wait(deployID)
}

var deployWaitPoll = 2 * time.Second

// activeFreezeReason returns why name is inside a deploy freeze window now,
// or "" when it is not or the lookup failed.
func activeFreezeReason(client *Client, name string) string {
	f, err := client.GetDeployFreeze(context.Background(), name)
	if err != nil || !f.Status.Frozen {
		return ""
	}
	if f.Status.Reason == "" {
		return "freeze window active"
	}
	return f.Status.Reason
}

func printDeploysWaitHuman(w io.Writer, r deploysWaitResult, timeout string) {
	if r.Status == "timeout" {
		_, _ = fmt.Fprintf(w, "timed out after %s waiting for deploy %s of %q\n", timeout, r.DeployID, r.App)
		printDashboardLink(w, r.WebURL)
		return
	}
	_, _ = fmt.Fprintf(w, "deploy %s of %q: %s\n", r.DeployID, r.App, r.Status)
	if r.Deploy.OutcomeReason != "" && r.Status != apiclient.DeployOutcomeHealthy {
		_, _ = fmt.Fprintf(w, "reason: %s\n", r.Deploy.OutcomeReason)
	}
	if r.Failure != nil {
		printDeployFailure(w, r.Failure)
	}
	if r.CrashLoop != "" {
		_, _ = fmt.Fprintln(w, r.CrashLoop)
	}
	if r.Smoke != nil {
		printWaitSmoke(w, r.App, *r.Smoke)
	}
	if r.URL != "" {
		_, _ = fmt.Fprintf(w, "url: %s\n", r.URL)
	}
	printDashboardLink(w, r.WebURL)
}

func printWaitSmoke(w io.Writer, app string, s apiclient.DeploySmokeResource) {
	if s.State == "pending" {
		_, _ = fmt.Fprintf(w, "smoke checks: still running, see apps smoke result %s\n", app)
		return
	}
	if s.State == smokeStateUnreadable {
		_, _ = fmt.Fprintf(w, "smoke result could not be read, see apps smoke result %s\n", app)
		return
	}
	_, _ = fmt.Fprintf(w, "smoke checks: %s\n", s.State)
	if s.State == "passed" {
		return
	}
	for _, run := range s.Runs {
		printSmokeRun(w, run)
	}
}

func appsDeploysWaitUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps deploys wait <name> [deploy-id] [flags]

Blocks until one deploy is healthy, failed, canceled, superseded or blocked
(a freeze window or approval), then prints the final status and, when it did
not succeed, the structured failure. Without deploy-id the newest deploy is
resolved once and then followed by id, so a later deploy or restart cannot
change the result. If the newest deploy is already healthy while a deploy
freeze is active, the request that should have created a new deploy was
probably refused (HTTP 423), so it exits blocked instead of reporting the old
deploy; pass the deploy id to wait on that deploy regardless.

Exit codes: 0 healthy, %[5]d failed, canceled, superseded or blocked, %[6]d
timeout.

A healthy deploy also prints the app's URL and, when the app has smoke checks,
their result, waiting for it within --timeout. The exit code stays 0 whatever
the checks found; "apps smoke result --wait" exits non-zero for a failed one.

Progress goes to stderr: a line per status change, plus one every
APP_DEPLOY_WAIT_PROGRESS_INTERVAL (default 30s) while nothing changes.

Flags:
  --timeout string          give up after this long (Go duration, default 10m)
  --poll-interval string    how often to re-check (Go duration, default 2s)
  --token string          API token (default: %[2]s env var, then the credentials file)
  --api-url string       control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string       named credentials profile to read (overrides APP_PROFILE, default "default")
  --json                    print the final result as JSON to stdout, nothing else
  --output string          output format: json, ndjson, yaml, table, wide, text or name (default table; --json is shorthand for --output json)
  --query string           JMESPath expression to filter the result before printing
  -h, --help               show this help
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, exitDeployNotHealthy, exitDeployTimeout)
}
