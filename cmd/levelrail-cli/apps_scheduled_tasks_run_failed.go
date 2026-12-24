package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"github.com/jmespath/go-jmespath"
)

const (
	jobRFDefaultSince = "24h"
	jobRFDefaultWait  = 10 * time.Minute
	jobRFDefaultPoll  = 2 * time.Second
	jobRFHistory      = 50
	jobRFCommandRunes = 100
)

const (
	jobRFPlanned      = "planned"
	jobRFStarted      = "started"
	jobRFSucceeded    = "succeeded"
	jobRFFailed       = "failed"
	jobRFSkipped      = "skipped_by_server"
	jobRFStillRunning = "still_running"
	jobRFLeftOut      = "left_out"
	jobRFRefused      = "refused"
	jobRFUnclear      = "unclear"
	jobRFNotChecked   = "not_checked"
	jobRFNotTried     = "not_tried"
)

// Stored statuses that are errors. Skips and replacements were decisions.
var jobRFFailedStatuses = []string{"failed", "timeout", "interrupted", "missed", "container_not_running"}

type jobRFRow struct {
	App          string     `json:"app"`
	Job          string     `json:"job,omitempty"`
	JobID        string     `json:"job_id,omitempty"`
	Command      string     `json:"command,omitempty"`
	FailedStatus string     `json:"failed_status,omitempty"`
	FailedAt     *time.Time `json:"failed_at,omitempty"`
	Result       string     `json:"result"`
	Detail       string     `json:"detail,omitempty"`
	RunID        string     `json:"run_id,omitempty"`
	LogCommand   string     `json:"log_command,omitempty"`

	rawApp string
	task   scheduledTaskResource
}

type jobRFResult struct {
	DryRun bool       `json:"dry_run"`
	Since  time.Time  `json:"since"`
	Jobs   []jobRFRow `json:"jobs"`
}

type jobRFRunner struct {
	prog    string
	client  *Client
	stderr  io.Writer
	since   time.Time
	wait    bool
	timeout time.Duration
	poll    time.Duration
}

func runAppsScheduledTasksRunFailed(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: b7f863c681de
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps scheduled-tasks run-failed", "print one JSON document to stdout and nothing else", stderr)
	var app, sinceFlag string
	var dryRun, yes bool
	r := jobRFRunner{prog: prog, stderr: stderr}
	fs.StringVar(&app, "app", "", "only this app (default: every app you can see)")
	fs.StringVar(&sinceFlag, "since", jobRFDefaultSince, "failures since: an age such as 24h or 7d, or an RFC3339 time with its zone")
	fs.BoolVar(&dryRun, "dry-run", false, "print the plan and start nothing")
	fs.BoolVar(&yes, "yes", false, "do not ask for confirmation")
	fs.BoolVar(&r.wait, "wait", false, "wait for each run and report its result")
	fs.DurationVar(&r.timeout, "wait-timeout", jobRFDefaultWait, "how long to wait for one run with --wait")
	fs.DurationVar(&r.poll, "poll", jobRFDefaultPoll, "status poll interval with --wait")
	fs.Usage = func() { _, _ = fmt.Fprint(stderr, jobRFUsage(prog)) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	if fs.NArg() > 0 {
		return reportError(stdout, stderr, jsonOut, newValidationError("run-failed takes no arguments, use --app NAME for one app"))
	}
	if r.wait && (r.timeout <= 0 || r.poll <= 0) {
		return reportError(stdout, stderr, jsonOut, newValidationError("--wait-timeout and --poll must be positive"))
	}
	// A query that cannot be read must not hide the result of jobs that already started.
	if of.Query != "" && !strings.HasPrefix(of.Query, fieldsQueryPrefix) {
		if _, err := jmespath.Compile(of.Query); err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--query %q: %s", of.Query, err))
		}
	}
	since, err := jobRFSince(sinceFlag, time.Now())
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	r.since = since
	r.client = apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	res := jobRFResult{DryRun: dryRun, Since: since}
	if res.Jobs, err = r.plan(ctx, app); err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}

	var names []string
	for _, row := range res.Jobs {
		if row.Result == jobRFPlanned {
			names = append(names, row.App+"/"+row.Job)
		}
	}
	if len(names) > 0 && !dryRun {
		jobRFPrint(stderr, res)
		q := fmt.Sprintf("Run %d job(s) again (%s); each command runs again in full and may send mail or charge money", len(names), strings.Join(names, ", "))
		if err := confirmAction(os.Stdin, stderr, q, yes, "--yes"); err != nil {
			return reportError(stdout, stderr, jsonOut, err)
		}
		r.apply(ctx, res.Jobs)
	}

	if rc := writeScheduledTaskResult(stdout, stderr, of, res, func() { jobRFPrint(stdout, res) }); rc != exitOK {
		return rc
	}
	return jobRFExit(res.Jobs)
}

func jobRFExit(rows []jobRFRow) int {
	has := func(results ...string) bool {
		return slices.ContainsFunc(rows, func(r jobRFRow) bool { return slices.Contains(results, r.Result) })
	}
	switch {
	case has(jobRFRefused, jobRFUnclear, jobRFNotChecked, jobRFNotTried):
		return exitAPIError
	case has(jobRFFailed, jobRFSkipped):
		return exitDeployFailed
	case has(jobRFStillRunning):
		return exitDeployTimeout
	}
	return exitOK
}

func jobRFSince(v string, now time.Time) (time.Time, error) {
	if t, err := time.Parse(time.RFC3339, v); err == nil {
		return t.UTC(), nil
	}
	var age time.Duration
	if days, found := strings.CutSuffix(v, "d"); found {
		if n, err := strconv.Atoi(days); err == nil {
			age = time.Duration(n) * 24 * time.Hour
		}
	} else if d, err := time.ParseDuration(v); err == nil {
		age = d
	}
	if age <= 0 {
		return time.Time{}, newValidationError("--since %q: use an age such as 24h or 7d, or an RFC3339 time with its zone (2026-01-31T22:00:00+01:00)", v)
	}
	return now.Add(-age).UTC().Truncate(time.Second), nil
}

func jobRFStatusCode(err error) int {
	var apiErr *apiError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode
	}
	return 0
}

// A rejected token or a rate limit would repeat for every job after it.
func jobRFStops(err error) bool {
	code := jobRFStatusCode(err)
	return code == http.StatusUnauthorized || code == http.StatusTooManyRequests
}

// plan lists the failed jobs in the window. Apps that cannot be read stay visible as not checked.
func (r jobRFRunner) plan(ctx context.Context, only string) ([]jobRFRow, error) {
	apps, err := r.client.ListApps(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var names []string
	for _, a := range apps {
		if only == "" || a.Name == only {
			names = append(names, a.Name)
		}
	}
	if only != "" && len(names) == 0 {
		return nil, newValidationError("%q is not an app you can see", sanitizeServerText(only))
	}
	slices.Sort(names)

	rows := []jobRFRow{}
	limited := false
	for _, name := range names {
		if limited {
			rows = append(rows, jobRFRow{App: sanitizeServerText(name), Result: jobRFNotChecked, Detail: "stopped after a rate limit"})
			continue
		}
		tasks, err := r.client.ListScheduledTasks(ctx, name)
		if err != nil {
			if jobRFStatusCode(err) == http.StatusUnauthorized {
				return nil, fmt.Errorf("list scheduled tasks: %w", err)
			}
			limited = jobRFStatusCode(err) == http.StatusTooManyRequests
			rows = append(rows, jobRFRow{App: sanitizeServerText(name), Result: jobRFNotChecked, Detail: sanitizeServerText("could not read its jobs: " + err.Error())})
			continue
		}
		for _, t := range tasks {
			if t.LastRunAt == nil || t.LastRunAt.Before(r.since) || !slices.Contains(jobRFFailedStatuses, t.LastRunStatus) {
				continue
			}
			row := jobRFNewRow(name, t)
			if why := jobRFExcluded(t); why != "" {
				row.Result, row.Detail = jobRFLeftOut, why
			}
			rows = append(rows, row)
		}
	}
	return rows, nil
}

func jobRFNewRow(app string, t scheduledTaskResource) jobRFRow {
	name := t.Name
	if name == "" {
		name = t.ID
	}
	at := t.LastRunAt.UTC()
	return jobRFRow{
		App: sanitizeServerText(app), Job: sanitizeServerText(name), JobID: sanitizeServerText(t.ID),
		Command: jobRFCommand(t), FailedStatus: sanitizeServerText(t.LastRunStatus), FailedAt: &at,
		Result: jobRFPlanned, rawApp: app, task: t,
	}
}

func jobRFExcluded(t scheduledTaskResource) string {
	switch {
	case !t.Enabled:
		return "switched off"
	case t.RunningSince != nil:
		return "running now"
	case t.AfterJob != "":
		after := t.AfterJobName
		if after == "" {
			after = t.AfterJob
		}
		return sanitizeServerText("runs after job " + after)
	}
	return ""
}

func jobRFCommand(t scheduledTaskResource) string {
	cmd := strings.Join(t.Command, " ")
	if t.HTTP != nil {
		path, _, _ := strings.Cut(t.HTTP.Path, "?")
		cmd = strings.TrimSpace("http " + t.HTTP.Method + " " + path)
	}
	runes := []rune(sanitizeServerText(cmd))
	if len(runes) > jobRFCommandRunes {
		return string(runes[:jobRFCommandRunes]) + "..."
	}
	return string(runes)
}

// apply starts one job at a time. A 403 is about its app, so only that app's other jobs are dropped.
func (r jobRFRunner) apply(ctx context.Context, rows []jobRFRow) {
	stopped := ""
	refused := map[string]bool{}
	for i := range rows {
		if rows[i].Result != jobRFPlanned {
			continue
		}
		if ctx.Err() != nil {
			stopped = "an interrupt"
		}
		if stopped != "" {
			rows[i].Result, rows[i].Detail = jobRFNotTried, "stopped after "+stopped
			continue
		}
		if refused[rows[i].rawApp] {
			rows[i].Result, rows[i].Detail = jobRFRefused, "not started, the server refused this app"
		} else if err := r.runOne(ctx, &rows[i]); jobRFStops(err) {
			stopped = "the server answered " + strconv.Itoa(jobRFStatusCode(err))
		} else if jobRFStatusCode(err) == http.StatusForbidden && rows[i].Result != jobRFUnclear {
			refused[rows[i].rawApp] = true
		}
		line := rows[i].App + "/" + rows[i].Job + ": " + rows[i].Result
		if rows[i].Detail != "" {
			line += ": " + rows[i].Detail
		}
		_, _ = fmt.Fprintln(r.stderr, line)
	}
}

// runOne reads the job and its history again, then sends the start exactly once.
func (r jobRFRunner) runOne(ctx context.Context, row *jobRFRow) error {
	id := row.task.ID
	now, err := r.client.GetScheduledTask(ctx, row.rawApp, id)
	if err != nil {
		row.Result, row.Detail = jobRFNotChecked, sanitizeServerText("not started, could not read the job again: "+err.Error())
		return err
	}
	switch why := jobRFExcluded(now); {
	case !slices.Contains(jobRFFailedStatuses, now.LastRunStatus):
		row.Result, row.Detail = jobRFLeftOut, sanitizeServerText("no longer failed, last run is "+now.LastRunStatus)
		return nil
	case why != "":
		row.Result, row.Detail = jobRFLeftOut, why
		return nil
	case !slices.Equal(now.Command, row.task.Command) || now.Mode != row.task.Mode || !reflect.DeepEqual(now.HTTP, row.task.HTTP):
		row.Result, row.Detail = jobRFLeftOut, "changed since the plan was shown, run again to see it"
		return nil
	}
	before, err := r.client.ListJobRuns(ctx, row.rawApp, id, "", jobRFHistory)
	if err != nil {
		row.Result, row.Detail = jobRFNotChecked, sanitizeServerText("not started, could not read its history: "+err.Error())
		return err
	}
	known := map[string]bool{}
	for _, run := range before {
		if run.Status == jobRunRunning || run.Status == jobRunQueued {
			row.Result, row.Detail = jobRFLeftOut, "a run is already "+run.Status
			return nil
		}
		known[run.ID] = true
	}

	started, err := r.client.RunScheduledTask(ctx, row.rawApp, id)
	if err != nil {
		code := jobRFStatusCode(err)
		if code == http.StatusNotImplemented || (code >= http.StatusBadRequest && code < http.StatusInternalServerError) {
			row.Result, row.Detail = jobRFRefused, sanitizeServerText(err.Error())
			return err
		}
		return r.afterUnclear(ctx, row, known, err)
	}
	return r.settle(ctx, row, started.RunID)
}

// The start may have landed: look for a new manual run, never send it a second time.
func (r jobRFRunner) afterUnclear(ctx context.Context, row *jobRFRow, known map[string]bool, sendErr error) error {
	runs, err := r.client.ListJobRuns(ctx, row.rawApp, row.task.ID, "", jobRFHistory)
	if err != nil {
		row.Result, row.Detail = jobRFUnclear, sanitizeServerText("not sent again, history not checked: "+sendErr.Error())
		return err
	}
	for _, run := range runs {
		if known[run.ID] || (run.Trigger != "manual" && run.Trigger != "api") {
			continue
		}
		err := r.settle(ctx, row, run.ID)
		if row.Detail == "" {
			row.Detail = "confirmed by reading the history"
		}
		return err
	}
	row.Result, row.Detail = jobRFUnclear, sanitizeServerText("no new run in the history, not sent again: "+sendErr.Error())
	return nil
}

// settle reports "started", or with --wait the stored outcome of this run only.
func (r jobRFRunner) settle(ctx context.Context, row *jobRFRow, runID string) error {
	row.Result = jobRFStarted
	if runID == "" {
		if r.wait {
			row.Result, row.Detail = jobRFUnclear, "started, but the server gave no run id, result not checked"
		}
		return nil
	}
	row.RunID = sanitizeServerText(runID)
	row.LogCommand = fmt.Sprintf("%s jobs logs %s %s --run %s", r.prog, row.App, row.JobID, row.RunID)
	if !r.wait {
		return nil
	}
	waitCtx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	var readErr error
	for {
		run, err := r.client.GetJobRun(waitCtx, row.rawApp, row.task.ID, runID)
		switch {
		case err == nil:
			readErr = nil
			switch {
			case run.Status == jobRunRunning || run.Status == jobRunQueued:
			case run.Status == jobRunSuccess:
				row.Result = jobRFSucceeded
				return nil
			case slices.Contains(jobRFFailedStatuses, run.Status):
				row.Result, row.Detail = jobRFFailed, "run ended as "+run.Status
				return nil
			default:
				row.Result, row.Detail = jobRFSkipped, sanitizeServerText("run ended as "+run.Status)
				return nil
			}
		case jobRFStops(err):
			row.Result, row.Detail = jobRFUnclear, sanitizeServerText("started, result not checked: "+err.Error())
			return err
		case waitCtx.Err() == nil:
			readErr = err
		}
		select {
		case <-waitCtx.Done():
			if readErr != nil {
				row.Result, row.Detail = jobRFUnclear, sanitizeServerText("started, result not checked: "+readErr.Error())
				return nil
			}
			row.Result, row.Detail = jobRFStillRunning, "read it with: "+row.LogCommand
			return nil
		case <-time.After(r.poll):
		}
	}
}

func jobRFPrint(w io.Writer, res jobRFResult) {
	_, _ = fmt.Fprintf(w, "failed scheduled jobs since %s, apps you can see:\n", res.Since.Format(time.RFC3339))
	if len(res.Jobs) == 0 {
		_, _ = fmt.Fprintln(w, "no failed jobs to run")
		return
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "APP\tJOB\tCOMMAND\tFAILED AT\tSTATUS\tRESULT\tDETAIL")
	for _, r := range res.Jobs {
		at := ""
		if r.FailedAt != nil {
			at = r.FailedAt.Format(time.RFC3339)
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", r.App, r.Job, r.Command, at, r.FailedStatus, r.Result, r.Detail)
	}
	_ = tw.Flush()
}

func jobRFUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps scheduled-tasks run-failed [--app NAME] [--since 24h] [--dry-run] [--yes] [--wait]

Runs again the scheduled jobs whose last run failed, one at a time, after
one confirmation. Each command runs again in full. Jobs that succeeded
since, are running, are switched off or run after another job are not
started. A start is never sent twice.

Flags:
  --app string              only this app (default: every app you can see)
  --since string            an age such as 24h or 7d, or an RFC3339 time with its zone (default %[6]s)
  --dry-run                 print the plan and start nothing
  --yes                     do not ask for confirmation
  --wait                    wait for each run and report its result
  --wait-timeout duration   how long to wait for one run (default %[7]s)
  --poll duration           status poll interval with --wait (default %[8]s)
  --token string            API token (default: %[2]s env var, then the credentials file)
  --api-url string          control plane base URL (default: %[3]s env var, then %[4]s)
  --profile string          named credentials profile to read (overrides %[5]s, default "default")
  --json                    print one JSON document to stdout, nothing else
  --output string           output format: json, ndjson, yaml, table, wide, text or name
  --query string            JMESPath expression to filter the result before printing
  -h, --help                show this help

Exit codes: %[9]d something was refused, unclear or not checked, %[10]d a run
did not succeed, %[11]d a run was still running when the wait ended.
`, prog, apiTokenEnvHelp, apiURLEnvHelp, defaultAPIURL, envProfile, jobRFDefaultSince, jobRFDefaultWait, jobRFDefaultPoll, exitAPIError, exitDeployFailed, exitDeployTimeout)
}
