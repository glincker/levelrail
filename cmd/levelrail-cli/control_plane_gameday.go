package main

import (
	"context"
	"fmt"
	"io"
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
	client, jsonOut, of, code, ok := drClient(prog, fs, args, ptrs, stderr, lookupEnv)
	if !ok {
		return code
	}
	ctx := context.Background()
	if !*last {
		if err := client.StartGameDay(ctx); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("start game day: %w", err))
		}
	}
	st, err := waitGameDay(ctx, client, lookupEnv, !*last)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, err)
	}
	if st.Report == nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("no game day has run yet: start one with %s control-plane gameday", prog))
	}
	if err := renderResult(stdout, of.Format, of.Query, st.Report, func() { printGameDay(stdout, *st.Report) }); err != nil {
		_, _ = fmt.Fprintln(stderr, err)
		return exitCodeForError(err)
	}
	rep := st.Report
	if rep.State != "passed" || (rep.RPOMet != nil && !*rep.RPOMet) || (rep.RTOMet != nil && !*rep.RTOMet) {
		return exitCheckFailed
	}
	return exitOK
}

func waitGameDay(ctx context.Context, c *Client, lookupEnv func(string) (string, bool), started bool) (apiclient.GameDayStatus, error) {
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
		if !started || !st.Running {
			return st, nil
		}
		select {
		case <-ctx.Done():
			return st, ctx.Err()
		case <-time.After(every):
		}
	}
}

func printGameDay(out io.Writer, r apiclient.GameDayReport) {
	_, _ = fmt.Fprintf(out, "Game day %s: %s\n", r.ID, r.State)
	for _, s := range r.Steps {
		line := fmt.Sprintf("  %-15s %-8s %s", s.Name, s.Status, (time.Duration(s.DurationMS) * time.Millisecond).Round(time.Millisecond))
		if s.EstimateSeconds > 0 {
			line += fmt.Sprintf(" (+%s estimated)", (time.Duration(s.EstimateSeconds) * time.Second))
		}
		if s.Detail != "" {
			line += "  " + s.Detail
		}
		_, _ = fmt.Fprintln(out, line)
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
