package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

const logResendPollEvery = 2 * time.Second

func runAppsLogDrainMissed(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 78984b687d70
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps log-drain missed", "print the plan as JSON to stdout and nothing else", stderr)
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps log-drain missed <name> [flags]\n\nShows the log lines an app's drain never received.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps log-drain missed", "app name")
	if !ok {
		return exitUsage
	}
	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	plan, err := client.GetMissedLogs(context.Background(), name)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("get missed logs of app %q: %w", name, err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, plan, func() { printLogResendPlan(stdout, plan) })
}

func runAppsLogDrainResend(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	fs, tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP := apiFlagSet(prog, "apps log-drain resend", "print the result as JSON to stdout and nothing else", stderr)
	var since, until string
	var dryRun, yes, wait, stop, showStatus bool
	fs.StringVar(&since, "since", "", "start of the range, RFC 3339 (default: the recorded holes)")
	fs.StringVar(&until, "until", "", "end of the range, RFC 3339 (needed with --since)")
	fs.BoolVar(&dryRun, "dry-run", false, "show the plan and send nothing")
	fs.BoolVar(&yes, "yes", false, "send the lines the plan shows")
	fs.BoolVar(&wait, "wait", false, "wait until the run ends")
	fs.BoolVar(&stop, "stop", false, "stop the running resend")
	fs.BoolVar(&showStatus, "status", false, "show the latest run and send nothing")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s apps log-drain resend <name> [flags]\n\nSends stored log lines to the app's saved drain again. Some may arrive twice.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	tokenFlag, apiURLFlag, profileFlag, jsonOut, of, exitCode, ok := parseAPIFlags(fs, args, apiFlagPtrs{tokenFlagP, apiURLFlagP, profileFlagP, jsonOutP, outputFlagP, queryFlagP}, prog, stderr)
	if !ok {
		return exitCode
	}
	name, ok := requireOneArg(fs, stderr, prog, "apps log-drain resend", "app name")
	if !ok {
		return exitUsage
	}
	if stop || showStatus {
		if (stop && showStatus) || dryRun || yes || wait || since != "" || until != "" {
			return reportError(stdout, stderr, jsonOut, newValidationError("--stop and --status are used alone"))
		}
		client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
		call, verb := client.GetLogResend, "read"
		if stop {
			call, verb = client.StopLogResend, "stop"
		}
		status, err := call(context.Background(), name)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("%s log resend of app %q: %w", verb, name, err))
		}
		return writeScheduledTaskResult(stdout, stderr, of, status, func() { printLogResendStatus(stdout, status, true) })
	}
	var req apiclient.LogResendRequest
	for _, f := range []struct {
		flag, value string
		dst         **time.Time
	}{{"since", since, &req.Since}, {"until", until, &req.Until}} {
		if f.value == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339Nano, f.value)
		if err != nil {
			return reportError(stdout, stderr, jsonOut, newValidationError("--%s must be an RFC 3339 time such as 2026-01-02T14:00:00Z", f.flag))
		}
		*f.dst = &t
	}

	client := apiClientFromFlags(prog, apiURLFlag, tokenFlag, profileFlag, lookupEnv)
	ctx := context.Background()
	plan, err := client.PlanLogResend(ctx, name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("plan log resend of app %q: %w", name, err))
	}
	if dryRun {
		return writeScheduledTaskResult(stdout, stderr, of, plan, func() { printLogResendPlan(stdout, plan) })
	}
	if !yes {
		printLogResendPlan(stderr, plan)
		return reportError(stdout, stderr, jsonOut, newValidationError("nothing was sent, pass --yes to send these lines"))
	}
	req.PlanID = plan.PlanID
	status, err := client.StartLogResend(ctx, name, req)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("resend logs of app %q: %w", name, err))
	}
	for wait && status.State == "running" {
		time.Sleep(logResendPollEvery)
		if status, err = client.GetLogResend(ctx, name); err != nil {
			return reportError(stdout, stderr, jsonOut, fmt.Errorf("read log resend of app %q: %w", name, err))
		}
	}
	code := writeScheduledTaskResult(stdout, stderr, of, status, func() { printLogResendStatus(stdout, status, req.Since != nil) })
	if code == exitOK && (status.State == "failed" || status.State == "stopped") {
		return exitCheckFailed
	}
	return code
}

func printLogResendPlan(out io.Writer, p apiclient.LogResendPlan) {
	host := p.Host
	if host == "" {
		host = "the saved drain"
	}
	_, _ = fmt.Fprintf(out, "app:   %s\nto:    %s (%s)\n", p.AppName, host, p.Type)
	for _, h := range p.Holes {
		_, _ = fmt.Fprintf(out, "hole:  %s to %s, %d lines not delivered\n", h.From.Format(time.RFC3339), h.To.Format(time.RFC3339), h.Lines)
	}
	_, _ = fmt.Fprintf(out, "lines: %d stored lines to send", p.Lines)
	if p.First != nil && p.Last != nil {
		_, _ = fmt.Fprintf(out, ", %s to %s", p.First.Format(time.RFC3339), p.Last.Format(time.RFC3339))
	}
	_, _ = fmt.Fprintln(out)
	if p.Expired {
		_, _ = fmt.Fprintln(out, "note:  part of the range is older than the log retention and cannot be sent")
	}
	if p.Lines > int64(p.MaxLines) {
		_, _ = fmt.Fprintf(out, "note:  one run sends at most %d lines, then run it again\n", p.MaxLines)
	}
	if p.Lines > 0 {
		_, _ = fmt.Fprintln(out, "note:  lines that did arrive in this range are stored twice by the receiver")
	}
}

func printLogResendStatus(out io.Writer, s apiclient.LogResendStatus, ranged bool) {
	_, _ = fmt.Fprintf(out, "resend: %s, %d of %d lines sent\n", s.State, s.Sent, s.Total)
	if s.Error != "" {
		_, _ = fmt.Fprintf(out, "reason: %s\n", s.Error)
	}
	switch {
	case s.ResumeSince == nil || s.Until == nil:
	case ranged:
		_, _ = fmt.Fprintf(out, "rest:   --since %s --until %s\n", s.ResumeSince.Format(time.RFC3339Nano), s.Until.Format(time.RFC3339Nano))
	default:
		_, _ = fmt.Fprintln(out, "rest:   run the same command again to continue")
	}
}
