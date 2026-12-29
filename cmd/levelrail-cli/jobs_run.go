package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const jobsRunOneShotUsage = `Usage:
  %[1]s jobs run <app> --command "CMD ARGS" [flags]
  %[1]s jobs run <app> [flags] -- <command> [args...]
  %[1]s jobs run <app> --spark FILE [--spark-arg ARG]...
  %[1]s jobs run <app> <job>        run an existing scheduled job now
  %[1]s jobs run --image IMAGE --project P [-- <command>]  run an image without an app

Run a command once, to completion, in a fresh container built from the app.
One-off runs and scheduled jobs follow console exec access rules: this needs
the root ability on the app and exec enabled for it.

Flags:
  --command STR       command to run (quotes group words; no shell involved)
  --completions N     runs that must succeed (default 1)
  --parallelism P     most runs at the same time (default 1)
  --backoff-limit B   failed attempts tolerated before the job fails (--spark
                      defaults to the jobs.spark_backoff_limit setting, 0)
  --timeout DURATION  per-attempt timeout, e.g. 10m
  --env K=V           override an app variable for this job (repeatable, not saved)
  --spark FILE        spark-submit preset: job file inside the app (no command needed)
  --spark-arg ARG     argument for the job file (repeatable)
  --spark-master M    local, local[N] or local[*]
  --spark-log-dir DIR driver log directory
  --wait              block until the job settles; exit 5 when it failed.
                      Ctrl-C or SIGTERM cancels the job on the server (exit 130)
  --keep-running-on-interrupt
                      with --wait, leave the job running when interrupted and
                      print how to cancel it
  --poll DURATION     status poll interval with --wait (default 2s)
`

// oneShotCancelTimeout bounds the cancel call made while the CLI is exiting.
const oneShotCancelTimeout = 10 * time.Second

// wantsOneShot reports whether a "jobs run" call asks for a one-shot job.
func wantsOneShot(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return true
		}
		if a == "--spark" || strings.HasPrefix(a, "--spark=") || a == "--command" || strings.HasPrefix(a, "--command=") || a == "-command" {
			return true
		}
	}
	return false
}

// splitCommand splits s into argv, honoring single and double quotes.
func splitCommand(s string) ([]string, error) {
	var out []string
	var cur strings.Builder
	var quote rune
	started := false
	for _, r := range s {
		switch {
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
		case r == '\'' || r == '"':
			quote, started = r, true
		case r == ' ' || r == '\t':
			if started || cur.Len() > 0 {
				out = append(out, cur.String())
				cur.Reset()
				started = false
			}
		default:
			cur.WriteRune(r)
		}
	}
	if quote != 0 {
		return nil, newValidationError("--command has an unterminated quote")
	}
	if started || cur.Len() > 0 {
		out = append(out, cur.String())
	}
	return out, nil
}

func runJobsOneShot(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "jobs run", "print the result as JSON to stdout and nothing else", stderr)
	var command string
	var completions, parallelism int
	backoffLimit := -1
	var timeout, poll time.Duration
	var wait, keepRunning bool
	var sf jobFlags
	env := stringMapFlag{}
	fs.Var(env, "env", "K=V, override an app variable for this job (repeatable)")
	fs.StringVar(&sf.sparkApp, "spark", "", "spark-submit preset: job file path inside the app")
	fs.Var(&sf.sparkArgs, "spark-arg", "spark preset: argument for the job file (repeatable)")
	fs.StringVar(&sf.sparkMaster, "spark-master", "", "spark preset: local, local[N] or local[*]")
	fs.StringVar(&sf.sparkLogDir, "spark-log-dir", "", "spark preset: driver log directory")
	fs.StringVar(&command, "command", "", "command to run")
	fs.IntVar(&completions, "completions", 1, "runs that must succeed")
	fs.IntVar(&parallelism, "parallelism", 1, "most runs at the same time")
	fs.IntVar(&backoffLimit, "backoff-limit", -1, "failed attempts tolerated before the job fails")
	fs.DurationVar(&timeout, "timeout", 0, "per-attempt timeout")
	fs.DurationVar(&poll, "poll", 2*time.Second, "status poll interval with --wait")
	fs.BoolVar(&wait, "wait", false, "block until the job settles")
	fs.BoolVar(&keepRunning, "keep-running-on-interrupt", false, "with --wait, leave the job running when interrupted")
	fs.Usage = func() { _, _ = fmt.Fprintf(stderr, jobsRunOneShotUsage, prog) }

	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	pos := fs.Args()
	fail := func(err error) int { return reportError(stdout, stderr, jsonOut, err) }
	if len(pos) < 1 {
		_, _ = fmt.Fprintf(stderr, "%s: jobs run: an app is required\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	app := pos[0]
	if strings.ContainsAny(app, "/:") {
		return fail(newValidationError("%q looks like an image; run an image without an app with: %s jobs run --image %s --project <project>", app, prog, app))
	}
	argv := pos[1:]
	if command != "" {
		parsed, err := splitCommand(command)
		if err != nil {
			return fail(err)
		}
		argv = append(parsed, argv...)
	}
	if sf.sparkApp != "" && len(argv) > 0 {
		return fail(newValidationError("--spark builds the command; remove --command and the arguments"))
	}
	if len(argv) == 0 && sf.sparkApp == "" {
		return fail(newValidationError("a command is required (--command \"...\" or after --)"))
	}

	req := apiclient.OneShotJobRequest{App: app, Command: argv, Completions: completions, Parallelism: parallelism, TimeoutSeconds: int(timeout.Seconds()), Spark: sf.sparkBody(), Env: env}
	if backoffLimit >= 0 {
		req.BackoffLimit = &backoffLimit
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	sigCtx := ctx
	if wait {
		// Registered before the create call so an early Ctrl-C still reaches the job.
		var stop context.CancelFunc
		sigCtx, stop = signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)
		defer stop()
		// A second signal kills the CLI if the cancel itself hangs.
		context.AfterFunc(sigCtx, stop)
	}
	job, err := client.RunOneShotJob(ctx, req)
	if err != nil {
		return fail(fmt.Errorf("run one-shot job on %q: %w", app, err))
	}
	warnOtherOneShots(prog, job, stderr)
	if wait {
		for job.State == "Running" {
			select {
			case <-sigCtx.Done():
				return interruptOneShot(prog, client, job, keepRunning, stderr)
			case <-time.After(poll):
			}
			next, err := client.GetOneShotJob(sigCtx, job.ID)
			if err != nil {
				if sigCtx.Err() != nil {
					continue
				}
				return fail(fmt.Errorf("get one-shot job %q: %w", job.ID, err))
			}
			job = next
		}
	}
	code := writeResult(stdout, stderr, of, job, func() { printOneShot(stdout, job) })
	if code == exitOK && wait && job.State == "Failed" {
		return exitDeployFailed
	}
	return code
}

// interruptOneShot cancels the awaited job, or says how to, since the job
// otherwise keeps running on the server after the CLI exits.
func interruptOneShot(prog string, client *Client, job apiclient.OneShotJob, keepRunning bool, stderr io.Writer) int {
	hint := fmt.Sprintf("%s jobs cancel %s", prog, job.ID)
	if keepRunning {
		_, _ = fmt.Fprintf(stderr, "%s: interrupted; job %s on %q keeps running. Cancel it with: %s\n", prog, job.ID, job.App, hint)
		return exitInterrupted
	}
	ctx, cancel := context.WithTimeout(context.Background(), oneShotCancelTimeout)
	defer cancel()
	if _, err := client.CancelOneShotJob(ctx, job.ID); err != nil {
		_, _ = fmt.Fprintf(stderr, "%s: cancel job %s on %q: %v\nit may still be running. Cancel it with: %s\n", prog, job.ID, job.App, err, hint)
		return exitInterrupted
	}
	_, _ = fmt.Fprintf(stderr, "%s: interrupted; cancelled job %s on %q (%d/%d completions had succeeded, %d run(s) in flight)\n",
		prog, job.ID, job.App, job.Succeeded, job.Completions, job.Active)
	return exitInterrupted
}

func runJobsCancel(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenP, apiURLP, profileP, jsonP, outputP, queryP := apiFlagSet(prog, "jobs cancel", "print the result as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %[1]s jobs cancel <job-id> [flags]\n  %[1]s jobs cancel <app> <job> <run-id> [flags]\n", prog)
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, code, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenP, apiURLP, profileP, jsonP, outputP, queryP}, prog, stderr)
	if !ok {
		return code
	}
	if fs.NArg() == 3 {
		app, job, run := fs.Arg(0), fs.Arg(1), fs.Arg(2)
		if err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).CancelJobRun(context.Background(), app, job, run); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel run %q: %w", run, err))
		}
		return writeResult(stdout, stderr, of, map[string]string{"run_id": run}, func() {
			_, _ = fmt.Fprintf(stdout, "stop requested for run %s of %q on %q\n", run, job, app)
		})
	}
	if fs.NArg() != 1 {
		_, _ = fmt.Fprintf(stderr, "%s: jobs cancel takes a one-off job id, or <app> <job> <run-id>\n\n", prog)
		fs.Usage()
		return exitUsage
	}
	job, err := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv).CancelOneShotJob(context.Background(), fs.Arg(0))
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("cancel job %q: %w", fs.Arg(0), err))
	}
	return writeResult(stdout, stderr, of, job, func() {
		_, _ = fmt.Fprintf(stdout, "cancel requested for job %s on %q\n", job.ID, job.App)
	})
}

// warnOtherOneShots names the app's jobs that were already running, so an earlier one is not forgotten.
func warnOtherOneShots(prog string, job apiclient.OneShotJob, stderr io.Writer) {
	for _, o := range job.OtherRunning {
		_, _ = fmt.Fprintf(stderr, "note: job %s on %q is also running (started %s); cancel it with: %s jobs cancel %s\n",
			o.ID, job.App, o.StartedAt.Format(time.RFC3339), prog, o.ID)
	}
}

func printOneShot(out io.Writer, j apiclient.OneShotJob) {
	_, _ = fmt.Fprintf(out, "job %s on %q: %s, %d/%d completions succeeded, %d failed attempt(s), %d running\n",
		j.ID, j.App, j.State, j.Succeeded, j.Completions, j.FailedAttempts, j.Active)
	if j.Message != "" {
		_, _ = fmt.Fprintln(out, j.Message)
	}
	if j.State == "Running" {
		_, _ = fmt.Fprintf(out, "re-run with --wait to block until it settles, or poll GET /api/v1/jobs/runs/%s\n", j.ID)
	}
}
