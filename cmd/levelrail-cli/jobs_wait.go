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

// Stored run statuses a wait cares about; anything else is a failure.
const (
	jobRunQueued  = "queued"
	jobRunRunning = "running"
	jobRunSuccess = "success"
)

// waitForJobRun polls a started run until it settles, prints its output and
// exits like a one-shot "jobs run --wait". The run has no cancel call, so an
// interrupt only stops watching.
func waitForJobRun(prog string, client *Client, app, job, runID string, poll time.Duration, of outputFlags, stdout, stderr io.Writer, jsonOut bool) int {
	if runID == "" {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("run of %q started, but the server did not return a run id to wait on", job))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	guard := newPollGuard()
	for {
		run, err := client.GetJobRun(ctx, app, job, runID)
		if err == nil && run.Status != jobRunRunning && run.Status != jobRunQueued {
			return printSettledRun(run, of, stdout, stderr)
		}
		if err == nil {
			guard.ok()
		} else if ctx.Err() == nil {
			if stop := guard.failed(err); stop != nil {
				return reportError(stdout, stderr, jsonOut, withResume(fmt.Errorf("get run %q: %w", runID, stop),
					fmt.Sprintf("%s jobs logs %s %s --run %s", prog, app, job, runID)))
			}
		}
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(stderr, "%s: interrupted; run %s keeps running. Read it with: %s jobs logs %s %s --run %s\n", prog, runID, prog, app, job, runID)
			return exitInterrupted
		case <-time.After(poll):
		}
	}
}

func printSettledRun(run apiclient.JobRunResource, of outputFlags, stdout, stderr io.Writer) int {
	code := writeResult(stdout, stderr, of, run, func() { printJobRun(run, stdout, stderr) })
	if code == exitOK && run.Status != jobRunSuccess {
		return exitDeployFailed
	}
	return code
}

// printJobRun puts the run output on stdout and everything about it on stderr.
func printJobRun(run apiclient.JobRunResource, stdout, stderr io.Writer) {
	_, _ = fmt.Fprintf(stderr, "run %s: %s (trigger %s, %d attempt(s), %s)\n", run.ID, run.Status, run.Trigger, run.Attempts, time.Duration(run.DurationMS)*time.Millisecond)
	if run.Message != "" {
		_, _ = fmt.Fprintf(stderr, "%s\n", run.Message)
	}
	_, _ = fmt.Fprint(stdout, safeLogText(run.Output))
	if run.Output != "" && !strings.HasSuffix(run.Output, "\n") {
		_, _ = fmt.Fprintln(stdout)
	}
	if run.OutputWithheld {
		_, _ = fmt.Fprintln(stderr, "output withheld: this token lacks the read_sensitive ability, so only the status and exit code are shown")
	}
}
