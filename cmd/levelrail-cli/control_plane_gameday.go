package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const gameDayPollEnv = "APP_GAMEDAY_POLL_INTERVAL"

// runGameDay handles "control-plane gameday": one timed run of preflight, restore drill and
// rehydrate plan, printed with totals against the RPO and RTO targets.
func runGameDay(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, ptrs := rehydrateFlags(prog, "gameday", stderr)
	fs.SetOutput(stderr)
	last := fs.Bool("last", false, "show the stored report of the last run instead of starting one")
	history := fs.Int("history", 0, "list this many past runs, newest first, instead of starting one")
	client, jsonOut, of, code, ok := drClient(prog, fs, args, ptrs, stderr, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	historySet := false
	fs.Visit(func(f *flag.Flag) { historySet = historySet || f.Name == "history" })
	if historySet {
		if *last || *history < 1 {
			return reportError(stdout, stderr, jsonOut, newValidationError("--history needs a number of runs, 1 or more, and cannot be combined with --last"))
		}
		return showGameDayHistory(ctx, client, *history, of, jsonOut, stdout, stderr)
	}
	var started apiclient.GameDayStarted
	if !*last {
		var err error
		if started, err = client.StartGameDay(ctx); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("start game day: %w", err))
		}
	}
	st, err := waitGameDay(ctx, client, lookupEnv, !*last, started.ID)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if st.Current != nil && st.Current.State == "interrupted" {
		if !*last {
			return reportError(stdout, stderr, jsonOut, errGameDayInterrupted)
		}
		_, _ = fmt.Fprintln(stderr, "Note: the newest run was interrupted by a control plane restart and has no result. This is the last finished run.")
	}
	// Never print an older run as the result of the one just started.
	if started.ID != "" && (st.Report == nil || st.Report.ID != started.ID) {
		return reportError(stdout, stderr, jsonOut, errGameDayNoResult)
	}
	if st.Report == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("no game day has run yet: start one with %s control-plane gameday", prog))
	}
	if err := renderResult(stdout, of.Format, of.Query, st.Report, func() { printGameDay(stdout, prog, *st.Report) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	rep := st.Report
	if rep.State != "passed" || (rep.RPOMet != nil && !*rep.RPOMet) || (rep.RTOMet != nil && !*rep.RTOMet) {
		return exitCheckFailed
	}
	return exitOK
}

var (
	errGameDayInterrupted = errors.New("the control plane restarted during the game day, so this run has no result: start it again")
	errGameDayNoResult    = errors.New("the game day ended without a stored result: check the control plane log, then start it again")
)

// gameDayNext is the command that fixes a step, by the server's reason code. Unknown codes and old reports have none.
var gameDayNext = map[string]string{
	"not_configured":    "control-plane-backups schedule set --help",
	"no_backup":         "control-plane-backups run-now",
	"backup_damaged":    "control-plane-backups run-now",
	"drill_key_missing": "control-plane-backups keys generate",
	"drill_key_wrong":   "control-plane-backups keys generate",
	"resources_blocked": "control-plane rehydrate plan",
	"newer_schema":      "upgrade --check",
	"timed_out":         "control-plane gameday",
	"busy":              "control-plane-backups drill status",
	"could_not_run":     "doctor",
}

type gameDayHistoryResult struct {
	Runs []apiclient.GameDayReport `json:"runs"`
}

func showGameDayHistory(ctx context.Context, client *Client, limit int, of outputFlags, jsonOut bool, stdout, stderr io.Writer) int {
	st, err := client.GetGameDayHistory(ctx, limit)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get game day history: %w", err))
	}
	res := gameDayHistoryResult{Runs: st.History}
	if res.Runs == nil {
		res.Runs = []apiclient.GameDayReport{}
	}
	if err := renderResult(stdout, of.Format, of.Query, res, func() { printGameDayHistory(stdout, res.Runs) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	return exitOK
}

func printGameDayHistory(out io.Writer, runs []apiclient.GameDayReport) {
	if len(runs) == 0 {
		_, _ = fmt.Fprintln(out, "No game day has run yet.")
		return
	}
	tw := tabwriter.NewWriter(out, 0, 4, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "STARTED\tSTATE\tRECOVERY TIME\tDATA LOSS WINDOW\tFAILED STEPS")
	for _, r := range runs {
		rto, rpo := "-", "-"
		if r.State != "interrupted" {
			rto = (time.Duration(r.MeasuredRTOSeconds) * time.Second).String()
		}
		if r.MeasuredRPOSeconds != nil {
			rpo = (time.Duration(*r.MeasuredRPOSeconds) * time.Second).String()
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%d\n", r.StartedAt.Local().Format("2006-01-02 15:04"), sanitizeServerText(r.State), rto, rpo, r.Failures)
	}
	_ = tw.Flush()
}

// gameDayHistoryLookup is how many past runs are searched for the started one, the most the server returns.
const gameDayHistoryLookup = 100

// findGameDay narrows st to the run with this id. done is false while that run is still going.
func findGameDay(ctx context.Context, c *Client, st apiclient.GameDayStatus, id string) (out apiclient.GameDayStatus, done bool, err error) {
	if st.Report != nil && st.Report.ID == id {
		return apiclient.GameDayStatus{Report: st.Report}, true, nil
	}
	if st.Current != nil && st.Current.ID == id {
		return apiclient.GameDayStatus{Current: st.Current}, st.Current.State != "running", nil
	}
	past, err := c.GetGameDayHistory(ctx, gameDayHistoryLookup)
	if err != nil {
		return st, false, fmt.Errorf("get game day history: %w", err)
	}
	for i := range past.History {
		run := &past.History[i]
		if run.ID != id {
			continue
		}
		if run.State == "interrupted" {
			return apiclient.GameDayStatus{Current: run}, true, nil
		}
		return apiclient.GameDayStatus{Report: run}, true, nil
	}
	return apiclient.GameDayStatus{}, true, nil
}

// waitGameDay returns the started run's own result, whatever else runs meanwhile. Without an id it can only watch
// the server's running flag.
func waitGameDay(ctx context.Context, c *Client, lookupEnv func(string) (string, bool), started bool, id string) (apiclient.GameDayStatus, error) {
	every := 2 * time.Second
	if v, ok := lookupEnv(gameDayPollEnv); ok {
		if d, err := time.ParseDuration(v); err == nil && d > 0 {
			every = d
		}
	}
	for {
		st, err := c.GetGameDay(ctx)
		if err != nil {
			return st, fmt.Errorf("get game day: %w", err)
		}
		if !started || (id == "" && !st.Running) {
			return st, nil
		}
		if id != "" {
			own, done, err := findGameDay(ctx, c, st, id)
			if err != nil || done {
				return own, err
			}
		}
		select {
		case <-ctx.Done():
			return st, ctx.Err()
		case <-time.After(every):
		}
	}
}

func printGameDay(out io.Writer, prog string, r apiclient.GameDayReport) {
	_, _ = fmt.Fprintf(out, "Game day %s: %s\n", sanitizeServerText(r.ID), sanitizeServerText(r.State))
	for _, s := range r.Steps {
		line := fmt.Sprintf("  %-15s %-8s %s", sanitizeServerText(s.Name), sanitizeServerText(s.Status), (time.Duration(s.DurationMS) * time.Millisecond).Round(time.Millisecond))
		if s.EstimateSeconds > 0 {
			line += fmt.Sprintf(" (+%s estimated)", (time.Duration(s.EstimateSeconds) * time.Second))
		}
		if s.Detail != "" {
			line += "  " + sanitizeServerText(s.Detail)
		}
		_, _ = fmt.Fprintln(out, line)
		if next := gameDayNext[s.Reason]; next != "" {
			_, _ = fmt.Fprintf(out, "  %-15s next: %s %s\n", "", prog, next)
		}
	}
	_, _ = fmt.Fprintf(out, "Total run time: %s\n", (time.Duration(r.TotalMS) * time.Millisecond).Round(time.Millisecond))
	_, _ = fmt.Fprintf(out, "Recovery time (RTO): %s\n", gameDayAgainst(r.MeasuredRTOSeconds, r.TargetRTOSeconds, r.RTOMet))
	if r.MeasuredRPOSeconds != nil {
		_, _ = fmt.Fprintf(out, "Data loss window (RPO): %s\n", gameDayAgainst(*r.MeasuredRPOSeconds, r.TargetRPOSeconds, r.RPOMet))
	} else {
		_, _ = fmt.Fprintln(out, "Data loss window (RPO): not measured")
	}
}

func gameDayAgainst(seconds, target int64, met *bool) string {
	s := (time.Duration(seconds) * time.Second).String()
	if target <= 0 {
		return s + " (no target set)"
	}
	verdict := "over target"
	if met != nil && *met {
		verdict = "within target"
	}
	return fmt.Sprintf("%s, %s %s", s, verdict, time.Duration(target)*time.Second)
}
