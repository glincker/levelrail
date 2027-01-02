package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// Run states of scheduled SQL the CLI acts on, as the API reports them.
const (
	sqlRunRunning     = "running"
	sqlRunSucceeded   = "succeeded"
	sqlRunUnknown     = "unknown"
	sqlRunInterrupted = "interrupted"
)

func runSQLSchedulesEdit(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 2a229f2ed7df
	var req apiclient.UpdateSQLScheduleRequest
	c, code, ok := parseDBAccess(prog, "databases sql-schedules edit", "databases sql-schedules edit <database> <id> [--name N] [--cron \"0 3 * * *\"] [--timezone Z] [flags]", args, 2, "a database name and a schedule id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&req.Name, "name", "", "new name (1 to 120 characters)")
		fs.StringVar(&req.Cron, "cron", "", "new five field cron expression, such as \"0 3 * * *\""+scheduleWordsHelp)
		fs.StringVar(&req.Timezone, "timezone", "", "new timezone of the cron expression, such as Europe/Berlin")
	})
	if !ok {
		return code
	}
	if req == (apiclient.UpdateSQLScheduleRequest{}) {
		return c.fail(newValidationError("give at least one of --name, --cron and --timezone; to run other SQL, add a new schedule"))
	}
	words, werr := scheduleFromWords("cron", &req.Cron)
	if werr != nil {
		return c.fail(werr)
	}
	s, err := c.client.UpdateSQLSchedule(context.Background(), c.rest[0], c.rest[1], req)
	if err != nil {
		return c.fail(fmt.Errorf("edit scheduled SQL %q on database %q: %w", c.rest[1], c.rest[0], err))
	}
	words.print(stderr, s.Timezone)
	return c.result(s, func() {
		next := "next run " + sqlScheduleTime(s.NextRunAt)
		if !s.Enabled {
			next = "still paused: " + oneLine(s.PausedReason, 160)
		}
		_, _ = fmt.Fprintf(stdout, "saved %s (cron %s, %s), %s\n", oneLine(s.Name, 60), safeTerminalText(s.Cron), safeTerminalText(s.Timezone), next)
	})
}

func runSQLSchedulesRun(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	var confirm string
	var wait bool
	var poll time.Duration
	c, code, ok := parseDBAccess(prog, "databases sql-schedules run", "databases sql-schedules run <database> <id> [--confirm <database>] [--wait] [flags]", args, 2, "a database name and a schedule id", stdout, stderr, lookupEnv, func(fs *flag.FlagSet) {
		fs.StringVar(&confirm, "confirm", "", "the database name again, required when the statement changes data")
		fs.BoolVar(&wait, "wait", false, "wait for the run and show its result; exit 5 when it did not succeed")
		fs.DurationVar(&poll, "poll", 2*time.Second, "status poll interval with --wait")
	})
	if !ok {
		return code
	}
	if poll <= 0 {
		return c.fail(newValidationError("--poll must be longer than 0"))
	}
	name, id := c.rest[0], c.rest[1]
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	s, err := findSQLSchedule(ctx, c, name, id)
	if err != nil {
		return c.fail(err)
	}
	if s.Writes && confirm != name {
		return c.fail(newValidationError("%q changes data in %q; add --confirm %s to run it now", oneLine(s.Name, 60), name, name))
	}
	run, err := c.client.RunSQLSchedule(ctx, name, id, apiclient.RunSQLScheduleRequest{Confirm: confirm})
	if err != nil {
		if sqlRunMayHaveStarted(err) {
			// On its own line, since the error text for a lost connection replaces a wrapped message.
			_, _ = fmt.Fprintf(stderr, "the statement may have started; look at \"%s databases sql-schedules runs %s %s\" before you run it again\n", prog, name, id)
		}
		return c.fail(fmt.Errorf("run scheduled SQL %q on database %q: %w", id, name, err))
	}
	if !wait {
		return c.result(run, func() {
			_, _ = fmt.Fprintf(stdout, "started %s (run %s)\n", oneLine(s.Name, 60), safeTerminalText(run.ID))
		})
	}
	return waitForSQLRun(ctx, prog, c, run, poll)
}

// sqlRunMayHaveStarted reports whether err leaves it open that the server started the run. Sending it again could then
// apply a change twice.
func sqlRunMayHaveStarted(err error) bool {
	var dry *apiclient.DryRunError
	if errors.As(err, &dry) {
		return false
	}
	var answered *apiError
	if !errors.As(err, &answered) {
		return true
	}
	switch answered.StatusCode {
	case http.StatusRequestTimeout:
		return true
	case http.StatusNotImplemented, http.StatusServiceUnavailable:
		return false
	}
	return answered.StatusCode >= http.StatusInternalServerError
}

func waitForSQLRun(ctx context.Context, prog string, c dbAccessCall, run apiclient.SQLRun, poll time.Duration) int {
	name, id := c.rest[0], c.rest[1]
	guard := newPollGuard()
	for run.Status == sqlRunRunning {
		select {
		case <-ctx.Done():
			_, _ = fmt.Fprintf(c.stderr, "%s: interrupted; run %s keeps going. See it with: %s databases sql-schedules runs %s %s\n", prog, safeTerminalText(run.ID), prog, name, id)
			return exitInterrupted
		case <-time.After(poll):
		}
		// Planned runs that are skipped meanwhile add rows, so look further back than the newest one.
		runs, err := c.client.ListSQLScheduleRuns(ctx, name, id, 20)
		if ctx.Err() != nil {
			continue
		}
		if err != nil {
			if err = guard.failed(err); err != nil {
				return c.fail(fmt.Errorf("run %s started, but reading its result failed: %w", run.ID, err))
			}
			continue
		}
		guard.ok()
		found := false
		for _, r := range runs {
			if r.ID == run.ID {
				run, found = r, true
				break
			}
		}
		if !found {
			return c.fail(fmt.Errorf("run %s started, but it is no longer in the run history", run.ID))
		}
	}
	code := c.result(run, func() { printSQLRunResult(c.stdout, run) })
	if code == exitOK && run.Status != sqlRunSucceeded {
		return exitDeployFailed
	}
	return code
}

func printSQLRunResult(w io.Writer, run apiclient.SQLRun) {
	_, _ = fmt.Fprintf(w, "%s in %s, rows %s\n", safeTerminalText(run.Status), time.Duration(run.DurationMs)*time.Millisecond, sqlRunRows(run))
	if run.Reason != "" {
		_, _ = fmt.Fprintln(w, oneLine(run.Reason, 300))
	}
	if run.Status == sqlRunUnknown || run.Status == sqlRunInterrupted {
		_, _ = fmt.Fprintln(w, "check the data before you run or resume this statement")
	}
	if run.FirstRows != nil {
		printSQLRunSample(w, *run.FirstRows)
	}
}
