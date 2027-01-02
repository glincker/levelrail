package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const jobsUsage = `Usage:
  %[1]s jobs list <app>
  %[1]s jobs get <app> <job>
  %[1]s jobs create <app> <name> --schedule CRON [flags] -- <command> [args...]
  %[1]s jobs create <app> <name> --schedule CRON --spark FILE [--spark-arg ARG]...
  %[1]s jobs create <app> <name> --after JOB [flags] -- <command> [args...]
  %[1]s jobs update <app> <job> [flags] [-- <command> [args...]]
  %[1]s jobs run <app> <job> [--wait] [--poll D]
  %[1]s jobs run <app> --command "CMD" [--completions N] [--parallelism P] [--backoff-limit B] [--timeout D] [--wait]
  %[1]s jobs run --image IMAGE --project P [flags] [-- <command> [args...]]
  %[1]s jobs image list|get|cancel [<job-id>] --project P
  %[1]s jobs rerun <app> <job-id> <run-id> [-- <command> [args...]]
  %[1]s jobs cancel <job-id>                 cancel a running one-off job
  %[1]s jobs cancel <app> <job> <run-id>     stop a running scheduled job run
  %[1]s jobs pause <app> <job>
  %[1]s jobs resume <app> <job>
  %[1]s jobs next --schedule CRON [--timezone ZONE] [--count N]
  %[1]s jobs import-crontab <app> --file FILE|- [--timezone ZONE] [--system] [--enable] [--dry-run] [--yes]
  %[1]s jobs preview-crontab <app> --file FILE|- [--timezone ZONE] [--system]
  %[1]s jobs history <app> [<job>] [--status STATUS] [--limit N]
  %[1]s jobs logs <app> <job> [--run RUN_ID]
  %[1]s jobs enable <app> <job>
  %[1]s jobs disable <app> <job>
  %[1]s jobs delete <app> <job> [--yes]
  %[1]s jobs health [--app NAME]
  %[1]s jobs tune <app>/<job> [--yes] [--run] [--dry-run]

A job runs a command, or in http mode calls a path on the app, on a cron
schedule (5 fields, or @hourly, @daily, @weekly, @monthly, @yearly). By default each run starts a fresh
container from the app's current image with the app's env, secrets, volumes
and network, and removes it afterwards (--mode exec runs it inside the
running container instead). <job> is the job's name or its ID. <command> is
a real argv, no shell involved; use "sh -c '...'" for a shell pipeline.

One-off runs and scheduled jobs follow console exec access rules: create,
update and run need the root ability on the app and exec enabled for it.

Flags for create and update:
  --schedule CRON        5-field cron expression
  --after JOB            run when this job of the same app succeeds, instead of on
                         a schedule (update --after "" unchains)
  --timezone ZONE        IANA zone the schedule is read in (default UTC)
  --mode MODE            fresh (default), exec or http
  --concurrency POLICY   allow, forbid (skip), replace, queue or queue-one
  --overlap POLICY       allow, skip or queue-one (what a run that is due while
                         the previous one still runs does)
  --alert-on-failure     report failed runs to job_failing alert rules
                         (--alert-on-failure=false turns it off)
  --keep-runs N          keep at most N runs of history (0: server default)
  --keep-days N          keep runs for at most N days (0: server default)
  --http-path PATH       http mode: path on the app to call (wakes it if asleep)
  --http-method METHOD   http mode: GET, POST (default), PUT, PATCH or DELETE
  --http-body TEXT       http mode: request body
  --background           http mode: await the app under the longer
                         background timeout (APP_JOBS_BACKGROUND_TIMEOUT)
  --timeout DURATION     per-attempt timeout, e.g. 10m
  --retries N            retries after a failed attempt
  --retry-backoff DUR    first retry delay, doubled each retry
  --heartbeat-url URL    ping this URL after each successful run (stored encrypted, only the host is shown)
  --heartbeat-fail-url URL
                         ping this URL after a failed run (default: heartbeat-url plus /fail)
  --heartbeat-clear      remove both heartbeat URLs
  --catch-up POLICY      skip (default) or run_once after control plane downtime
  --catch-up-lookback D  how far back run_once still applies
  --cpu CORES            CPU limit for a fresh container, e.g. 0.5
  --memory MB            memory limit in MiB for a fresh container
  --warn-after DURATION  alert when a run exceeds this
  --disabled             create the job disabled
  --spark FILE           spark-submit job preset: the job file inside the app (no
                         command needed; local mode, memory and timeout from the
                         live jobs.spark_* settings)
  --spark-arg ARG        argument for the job file (repeatable)
  --spark-master M       local, local[N] or local[*] (default local[2])
  --spark-log-dir DIR    where the driver log file lands (default set by the server)

Run "%[1]s apps alerts create <app> --kind scheduled_task_failure
--scheduled-task-id ID --restart-count-threshold 1" to be alerted on failure
(also kinds scheduled_task_missed and scheduled_task_running_long).
`

func runJobs(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if len(args) == 0 {
		_, _ = fmt.Fprintf(stderr, jobsUsage, prog)
		return exitUsage
	}
	switch args[0] {
	case "-h", "--help", "help":
		_, _ = fmt.Fprintf(stdout, jobsUsage, prog)
		return exitOK
	case "image":
		return runJobsImage(prog, args[1:], stdout, stderr, lookupEnv)
	case "run":
		if wantsImageJob(args[1:]) {
			return runJobsRunImage(prog, args[1:], stdout, stderr, lookupEnv)
		}
		if wantsOneShot(args[1:]) {
			return runJobsOneShot(prog, args[1:], stdout, stderr, lookupEnv)
		}
		return runJobsVerb(prog, "run", args[1:], stdout, stderr, lookupEnv)
	case "rerun":
		return runRunRerun(prog, "jobs rerun", (*Client).RerunJobRun, args[1:], stdout, stderr, lookupEnv)
	case "import-crontab":
		return runJobsImportCrontab(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "preview-crontab":
		return runJobsPreviewCrontab(prog, args[1:], os.Stdin, stdout, stderr, lookupEnv)
	case "health":
		return runAPICmd(prog, jobsHealthCommand(), args[1:], stdout, stderr, lookupEnv)
	case "tune":
		return runJobsTune(prog, args[1:], stdout, stderr, lookupEnv)
	case "cancel":
		return runJobsCancel(prog, args[1:], stdout, stderr, lookupEnv)
	case "list", "get", "create", "update", "history", "logs", "enable", "disable", "pause", "resume", "delete", "next":
		return runJobsVerb(prog, args[0], args[1:], stdout, stderr, lookupEnv)
	default:
		_, _ = fmt.Fprintf(stderr, "%s: unknown jobs subcommand %q\n\n", prog, args[0])
		_, _ = fmt.Fprintf(stderr, jobsUsage, prog)
		return exitUsage
	}
}

type jobFlags struct {
	schedule, timezone, mode, concurrency, catchUp string
	timeout, retryBackoff, catchUpLookback, warn   time.Duration
	retries, memoryMB                              int
	cpu                                            float64
	disabled, background                           bool
	httpPath, httpMethod, httpBody                 string
	hbURL, hbFailURL                               string
	hbClear                                        bool
	count                                          int
	status, runID                                  string
	limit                                          int
	overlap                                        string
	alertOnFailure                                 *bool
	keepRuns, keepDays                             *int
	sparkApp, sparkMaster, sparkLogDir             string
	sparkArgs                                      sparkArgList
	after                                          *string
}

// sparkArgList collects repeated --spark-arg values.
type sparkArgList []string

func (l *sparkArgList) String() string { return strings.Join(*l, " ") }
func (l *sparkArgList) Set(v string) error {
	*l = append(*l, v)
	return nil
}

func (f jobFlags) sparkBody() *apiclient.JobSpark {
	if f.sparkApp == "" {
		return nil
	}
	return &apiclient.JobSpark{Application: f.sparkApp, Args: f.sparkArgs, Master: f.sparkMaster, LogDir: f.sparkLogDir}
}

func (f jobFlags) apply(req *scheduledTaskRequest) {
	req.Schedule, req.Timezone, req.Mode, req.ConcurrencyPolicy, req.CatchUp = f.schedule, f.timezone, f.mode, f.concurrency, f.catchUp
	req.TimeoutSeconds, req.MaxRetries = int(f.timeout.Seconds()), f.retries
	req.RetryBackoffSeconds = int(f.retryBackoff.Seconds())
	req.CatchUpLookbackSeconds, req.WarnAfterSeconds = int(f.catchUpLookback.Seconds()), int(f.warn.Seconds())
	req.CPULimitMillis, req.MemoryLimitMB = int(f.cpu*1000), f.memoryMB
	req.HeartbeatURL, req.HeartbeatFailURL, req.HeartbeatClear = f.hbURL, f.hbFailURL, f.hbClear
	if f.httpPath != "" || f.httpMethod != "" || f.httpBody != "" || f.background {
		req.HTTP = &apiclient.JobHTTP{Method: f.httpMethod, Path: f.httpPath, Body: f.httpBody, Background: f.background}
	}
	if f.overlap != "" {
		req.ConcurrencyPolicy = f.overlap
	}
	req.AlertOnFailure, req.KeepRuns, req.KeepDays = f.alertOnFailure, f.keepRuns, f.keepDays
	req.Spark, req.AfterJob = f.sparkBody(), f.after
}

// intPtrFlag parses a non-negative int flag into a pointer so unset stays nil.
func intPtrFlag(dst **int) func(string) error {
	return func(v string) error {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return fmt.Errorf("must be a non-negative integer")
		}
		*dst = &n
		return nil
	}
}

func runJobsVerb(prog, verb string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "jobs "+verb, "print the result as JSON to stdout and nothing else", stderr)
	var f jobFlags
	fs.StringVar(&f.schedule, "schedule", "", "5-field cron expression"+scheduleWordsHelp)
	fs.StringVar(&f.timezone, "timezone", "", "IANA time zone the schedule is read in")
	fs.Func("after", "run when this job of the same app succeeds", func(v string) error {
		f.after = &v
		return nil
	})
	fs.StringVar(&f.mode, "mode", "", "fresh or exec")
	fs.StringVar(&f.concurrency, "concurrency", "", "allow, forbid, replace, queue or queue-one")
	fs.Func("overlap", "allow, skip or queue-one", func(v string) error {
		switch v {
		case "allow", "skip", "queue-one":
			f.overlap = v
			return nil
		}
		return fmt.Errorf("must be allow, skip or queue-one")
	})
	fs.BoolFunc("alert-on-failure", "report failed runs to job_failing alert rules", func(v string) error {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return err
		}
		f.alertOnFailure = &b
		return nil
	})
	fs.Func("keep-runs", "keep at most this many runs (0: server default)", intPtrFlag(&f.keepRuns))
	fs.Func("keep-days", "keep runs for at most this many days (0: server default)", intPtrFlag(&f.keepDays))
	fs.StringVar(&f.sparkApp, "spark", "", "spark-submit preset: job file path inside the app")
	fs.Var(&f.sparkArgs, "spark-arg", "spark preset: argument for the job file (repeatable)")
	fs.StringVar(&f.sparkMaster, "spark-master", "", "spark preset: local, local[N] or local[*]")
	fs.StringVar(&f.sparkLogDir, "spark-log-dir", "", "spark preset: driver log directory")
	fs.StringVar(&f.catchUp, "catch-up", "", "skip or run_once")
	fs.DurationVar(&f.timeout, "timeout", 0, "per-attempt timeout")
	fs.DurationVar(&f.retryBackoff, "retry-backoff", 0, "first retry delay")
	fs.DurationVar(&f.catchUpLookback, "catch-up-lookback", 0, "catch-up lookback window")
	fs.DurationVar(&f.warn, "warn-after", 0, "alert when a run exceeds this")
	fs.IntVar(&f.retries, "retries", 0, "retries after a failed attempt")
	fs.IntVar(&f.memoryMB, "memory", 0, "memory limit in MiB")
	fs.Float64Var(&f.cpu, "cpu", 0, "CPU limit in cores")
	fs.BoolVar(&f.disabled, "disabled", false, "create the job disabled")
	fs.StringVar(&f.httpPath, "http-path", "", "http mode: path to call on the app")
	fs.StringVar(&f.httpMethod, "http-method", "", "http mode: request method")
	fs.StringVar(&f.httpBody, "http-body", "", "http mode: request body")
	fs.StringVar(&f.hbURL, "heartbeat-url", "", "ping this URL after each successful run (stored encrypted)")
	fs.StringVar(&f.hbFailURL, "heartbeat-fail-url", "", "ping this URL after a failed run (default heartbeat-url plus /fail)")
	fs.BoolVar(&f.hbClear, "heartbeat-clear", false, "remove the job's heartbeat URLs")
	fs.BoolVar(&f.background, "background", false, "http mode: await under the background timeout")
	fs.IntVar(&f.count, "count", 5, "next: how many upcoming runs to print")
	fs.StringVar(&f.status, "status", "", "history: only runs with this status")
	fs.StringVar(&f.runID, "run", "", "logs: a specific run ID (default the latest)")
	fs.IntVar(&f.limit, "limit", 0, "history: at most this many runs")
	var wait bool
	var poll time.Duration
	if verb == "run" {
		fs.BoolVar(&wait, "wait", false, "block until the run settles, print its output; exit 5 when it failed")
		fs.DurationVar(&poll, "poll", 2*time.Second, "status poll interval with --wait")
	}
	var yes bool
	if verb == "delete" {
		fs.BoolVar(&yes, "yes", false, "delete without asking for confirmation")
	}
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, jobsUsage, prog) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	label := "jobs " + verb
	need := map[string]int{"list": 1, "get": 2, "create": 2, "update": 2, "run": 2, "history": 1, "logs": 2, "enable": 2, "disable": 2, "pause": 2, "resume": 2, "delete": 2, "next": 0}[verb]
	if len(pos) < need || (verb != "create" && verb != "update" && verb != "history" && len(pos) != need) || (verb == "history" && len(pos) > 2) {
		_, _ = fmt.Fprintf(stderr, "%s: %s: wrong number of arguments\n\n", prog, label)
		fs.Usage()
		return exitUsage
	}
	words, werr := scheduleFromWords("schedule", &f.schedule)
	if werr != nil {
		return reportError(stdout, stderr, jsonOut, werr)
	}
	if verb == "next" {
		// Nothing is saved here, so only a translation is worth showing.
		if words.words != words.cron {
			words.print(stderr, f.timezone)
		}
		if said := cronWords(f.schedule, orStr(f.timezone, "UTC")); said != "" {
			_, _ = fmt.Fprintln(stderr, said)
		}
		return jobsNext(f.schedule, f.timezone, f.count, time.Now(), stdout, stderr)
	}
	app := pos[0]
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }

	switch verb {
	case "list":
		jobs, err := client.ListJobs(ctx, app)
		if err != nil {
			return fail(fmt.Errorf("list jobs for %q: %w", app, err))
		}
		return writeResult(stdout, stderr, of, jobs, func() { printJobsTable(stdout, app, jobs) })
	case "get":
		job, err := client.GetJob(ctx, app, pos[1])
		if err != nil {
			return fail(fmt.Errorf("get job %q: %w", pos[1], err))
		}
		return writeResult(stdout, stderr, of, job, func() { printJob(stdout, job) })
	case "create":
		if f.schedule == "" && (f.after == nil || *f.after == "") {
			return fail(newValidationError("--schedule or --after is required"))
		}
		if f.mode == "http" && f.httpPath == "" {
			return fail(newValidationError("--http-path is required with --mode http"))
		}
		if f.mode != "http" && f.sparkApp == "" && len(pos) < 3 {
			return fail(newValidationError("a command is required after -- (jobs create <app> <name> --schedule CRON -- <command>)"))
		}
		req := scheduledTaskRequest{Name: pos[1], Command: pos[2:], Enabled: !f.disabled}
		if f.sparkApp != "" && len(pos) > 2 {
			return fail(newValidationError("--spark builds the command; remove the arguments after the job name"))
		}
		f.apply(&req)
		job, err := client.CreateJob(ctx, app, req)
		if err != nil {
			return fail(fmt.Errorf("create job for %q: %w", app, err))
		}
		words.print(stderr, job.Timezone)
		return writeResult(stdout, stderr, of, job, func() {
			_, _ = fmt.Fprintf(stdout, "job %q created for app %q (id %s)\n", jobLabelOf(job), app, job.ID)
		})
	case "update":
		req := scheduledTaskRequest{}
		f.apply(&req)
		if len(pos) > 2 {
			req.Command = pos[2:]
		}
		current, err := client.GetJob(ctx, app, pos[1])
		if err != nil {
			return fail(fmt.Errorf("get job %q: %w", pos[1], err))
		}
		req.Enabled = current.Enabled
		if f.disabled {
			req.Enabled = false
		}
		if req.Command == nil {
			req.Command = current.Command
		}
		if req.Schedule == "" {
			req.Schedule = current.Schedule
		}
		job, err := client.UpdateJob(ctx, app, current.ID, req)
		if err != nil {
			return fail(fmt.Errorf("update job %q: %w", pos[1], err))
		}
		words.print(stderr, job.Timezone)
		return writeResult(stdout, stderr, of, job, func() { _, _ = fmt.Fprintf(stdout, "job %q updated\n", jobLabelOf(job)) })
	case "run":
		job, err := client.RunJob(ctx, app, pos[1])
		if err != nil {
			return fail(fmt.Errorf("run job %q: %w", pos[1], err))
		}
		if wait {
			return waitForJobRun(prog, client, app, pos[1], job.RunID, poll, of, stdout, stderr, jsonOut)
		}
		return writeResult(stdout, stderr, of, job, func() {
			_, _ = fmt.Fprintf(stdout, "job %q started (run %s); follow it with: %s jobs logs %s %s --run %s\n",
				jobLabelOf(job), job.RunID, prog, app, pos[1], job.RunID)
		})
	case "enable", "disable", "pause", "resume":
		on := verb == "enable" || verb == "resume"
		job, err := client.SetJobEnabled(ctx, app, pos[1], on)
		if err != nil {
			return fail(fmt.Errorf("%s job %q: %w", verb, pos[1], err))
		}
		done := map[string]string{"enable": "enabled", "disable": "disabled", "pause": "paused", "resume": "resumed"}[verb]
		return writeResult(stdout, stderr, of, job, func() { _, _ = fmt.Fprintf(stdout, "job %q %s\n", jobLabelOf(job), done) })
	case "delete":
		if err := confirmOnTerminal(os.Stdin, stderr, fmt.Sprintf("Delete job %q of %q and its history", pos[1], app), yes); err != nil {
			return fail(err)
		}
		if err := client.DeleteJob(ctx, app, pos[1]); err != nil {
			return fail(fmt.Errorf("delete job %q: %w", pos[1], err))
		}
		_, _ = fmt.Fprintf(stdout, "job %q deleted\n", pos[1])
		return exitOK
	case "history":
		job := ""
		if len(pos) == 2 {
			job = pos[1]
		}
		runs, err := client.ListJobRuns(ctx, app, job, f.status, f.limit)
		if err != nil {
			return fail(fmt.Errorf("job history for %q: %w", app, err))
		}
		return writeResult(stdout, stderr, of, runs, func() { printRunsTable(stdout, runs, app, job, f.status) })
	default:
		return jobsLogs(ctx, client, app, pos[1], f.runID, of, stdout, stderr, jsonOut)
	}
}

func jobsLogs(ctx context.Context, client *Client, app, job, runID string, of outputFlags, stdout, stderr io.Writer, jsonOut bool) int {
	if runID == "" {
		runs, err := client.ListJobRuns(ctx, app, job, "", 1)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("find latest run of %q: %w", job, err))
		}
		if len(runs) == 0 {
			_, _ = fmt.Fprintf(stderr, "job %q has not run yet: run %s jobs run %s %s\n", job, cliProg, shellWord(app), shellWord(job))
			return exitOK
		}
		runID = runs[0].ID
	}
	run, err := client.GetJobRun(ctx, app, job, runID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get run %q: %w", runID, err))
	}
	return writeResult(stdout, stderr, of, run, func() { printJobRun(run, stdout, stderr) })
}

func jobLabelOf(j scheduledTaskResource) string {
	if j.Name != "" {
		return j.Name
	}
	return j.ID
}

func printJobsTable(out io.Writer, app string, jobs []scheduledTaskResource) {
	if len(jobs) == 0 {
		_, _ = fmt.Fprintln(out, emptyNextStep("jobs", "jobs create "+shellWord(app)+" <name> --schedule CRON -- <command>"))
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "NAME\tID\tSCHEDULE\tWHEN\tMODE\tENABLED\tLAST RUN\tNEXT RUN\tCOMMAND")
	for _, j := range jobs {
		next := "-"
		if j.NextRunAt != nil {
			next = j.NextRunAt.Format(time.RFC3339)
		}
		tz := ""
		if j.Timezone != "" && j.Timezone != "UTC" {
			tz = " " + j.Timezone
		}
		schedule := j.Schedule + tz
		when := orStr(cronWords(j.Schedule, orStr(j.Timezone, "UTC")), "-")
		if j.AfterJob != "" {
			schedule, when = "after "+orStr(j.AfterJobName, j.AfterJob), "-"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%t\t%s\t%s\t%s\n", jobLabelOf(j), j.ID, schedule, when, j.Mode, j.Enabled, lastRunSummary(j), next, jobTarget(j))
	}
	_ = tw.Flush()
}

func printJob(out io.Writer, j scheduledTaskResource) {
	_, _ = fmt.Fprintf(out, "name:        %s\nid:          %s\napp:         %s\nmode:        %s\ncommand:     %s\nschedule:    %s (%s)\nenabled:     %t\nconcurrency: %s\n",
		j.Name, j.ID, j.ServiceName, j.Mode, jobTarget(j), j.Schedule, orStr(j.Timezone, "UTC"), j.Enabled, j.ConcurrencyPolicy)
	if words := cronWords(j.Schedule, orStr(j.Timezone, "UTC")); words != "" && j.AfterJob == "" {
		_, _ = fmt.Fprintf(out, "in words:    %s\n", words)
	}
	if j.AfterJob != "" {
		_, _ = fmt.Fprintf(out, "runs after:  %s (the schedule is ignored)\n", orStr(j.AfterJobName, j.AfterJob))
	}
	_, _ = fmt.Fprintf(out, "timeout:     %ds, retries %d (backoff %ds), catch-up %s\n", j.TimeoutSeconds, j.MaxRetries, j.RetryBackoffSeconds, orStr(j.CatchUp, "skip"))
	_, _ = fmt.Fprintf(out, "guards:      overlap %s, alert on failure %t, keep %d runs, %d days (0: default)\n",
		orStr(j.OverlapPolicy, j.ConcurrencyPolicy), j.AlertOnFailure, j.KeepRuns, j.KeepDays)
	_, _ = fmt.Fprintf(out, "source:      %s\nlast run:    %s\nfailures:    %d in a row, %d missed\n", orStr(j.Source, "api"), lastRunSummary(j), j.ConsecutiveFailures, j.ConsecutiveMissed)
	if j.ConsecutiveFailures > 0 {
		_, _ = fmt.Fprintf(out, "output:      %s jobs logs %s %s\n", cliProg, shellWord(j.ServiceName), shellWord(jobLabelOf(j)))
	}
	if j.NextRunAt != nil {
		_, _ = fmt.Fprintf(out, "next run:    %s\n", j.NextRunAt.Format(time.RFC3339))
	}
	// Host only: the API never returns the heartbeat URL, and the CLI must not guess at it.
	if j.HeartbeatConfigured || j.HeartbeatHost != "" {
		_, _ = fmt.Fprintf(out, "heartbeat:   %s\n", orStr(j.HeartbeatHost, "configured"))
	}
}

func orStr(v, def string) string {
	if v == "" {
		return def
	}
	return v
}

func printRunsTable(out io.Writer, runs []jobRunResource, app, job, status string) {
	if len(runs) == 0 {
		if status != "" {
			_, _ = fmt.Fprintf(out, "no runs with status %s: drop --status to see all runs\n", shellWord(status))
			return
		}
		name := "<job>"
		if job != "" {
			name = shellWord(job)
		}
		_, _ = fmt.Fprintf(out, "no runs yet: run %s jobs run %s %s\n", cliProg, shellWord(app), name)
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "RUN\tJOB\tSTATUS\tTRIGGER\tSTARTED\tDURATION\tEXIT\tATTEMPTS\tNODE")
	for _, r := range runs {
		exit := "-"
		if r.ExitCode != nil {
			exit = fmt.Sprint(*r.ExitCode)
		}
		node := r.NodeID
		if node == "" {
			node = "local"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\t%s\t%d\t%s\n", r.ID, orStr(r.OneOffJobID, orStr(r.JobName, r.TaskID)), r.Status, r.Trigger,
			r.StartedAt.Format(time.RFC3339), (time.Duration(r.DurationMS) * time.Millisecond).Round(time.Millisecond), exit, r.Attempts, node)
	}
	_ = tw.Flush()
}

func jobTarget(j scheduledTaskResource) string {
	if j.Mode == "http" && j.HTTP != nil {
		bg := ""
		if j.HTTP.Background {
			bg = " (background)"
		}
		return flattenCell(orStr(j.HTTP.Method, "POST")+" "+j.HTTP.Path) + bg
	}
	if j.CommandWithheld {
		return "(hidden: needs read_sensitive)"
	}
	return flattenCell(strings.Join(j.Command, " "))
}
