package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// runDeliveryMetrics prints deploy frequency, lead time, change failure rate and time to restore.
func runDeliveryMetrics(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	// ref: 88ac1c8b93ea
	fs, t, a, p, j, o, q := apiFlagSet(prog, "delivery-metrics", "print the metrics as JSON to stdout and nothing else", stderr)
	app := fs.String("app", "", "only this app")
	project := fs.String("project", "", "only the apps of this project id")
	window := fs.String("window", "", "how far back to look, for example 7d or 90d (default 30d)")
	fs.Usage = func() {
		_, _ = fmt.Fprintf(stderr, "Usage:\n  %s delivery-metrics [--app <name> | --project <id>] [--window 30d] [flags]\n\nDelivery metrics from deploy history, over the apps you can read.\n\nFlags:\n", prog)
		fs.PrintDefaults()
	}
	client, jsonOut, of, exitCode, ok := parseListClient(fs, args, apiFlagPtrs{t, a, p, j, o, q}, prog, stderr, lookupEnv)
	if !ok {
		return exitCode
	}
	if *app != "" && *project != "" {
		return reportError(stdout, stderr, jsonOut, errors.New("use --app or --project, not both"))
	}
	m, err := client.DeliveryMetrics(context.Background(), *app, *project, *window)
	if err != nil {
		return reportError(stdout, stderr, jsonOut, fmt.Errorf("delivery metrics: %w", err))
	}
	return writeScheduledTaskResult(stdout, stderr, of, m, func() { printDeliveryMetrics(stdout, m) })
}

func printDeliveryMetrics(w io.Writer, m apiclient.DeliveryMetrics) {
	_, _ = fmt.Fprintf(w, "%d apps in scope, %s to %s\n", m.AppsInScope, m.CoveredSince.Format("2006-01-02"), m.Until.Format("2006-01-02"))
	if m.Truncated {
		_, _ = fmt.Fprintln(w, "Truncated: history exceeds the scan limit, only the newest deploys are counted.")
	}
	line := func(label string, v apiclient.DeliveryMetric, format func(float64) string) {
		text := "unknown (" + v.Unknown + ")"
		if v.Value != nil {
			text = format(*v.Value)
		}
		_, _ = fmt.Fprintf(w, "%-20s %s, %d samples\n", label, text, v.Samples)
	}
	duration := func(s float64) string { return (time.Duration(s) * time.Second).String() }
	line("Deploy frequency", m.DeployFrequency, func(v float64) string { return fmt.Sprintf("%.2f per day", v) })
	line("Lead time", m.LeadTime, duration)
	line("Change failure rate", m.ChangeFailureRate, func(v float64) string { return fmt.Sprintf("%.1f%%", v*100) })
	line("Time to restore", m.TimeToRestore, duration)
	_, _ = fmt.Fprintf(w, "%d changes, %d failed, %d rollbacks, %d apps still failing\n", m.Changes, m.FailedChanges, m.Rollbacks, m.OpenFailures)
}
