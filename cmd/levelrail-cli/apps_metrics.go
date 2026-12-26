package main

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

// The server decides which metric names are valid, so the CLI keeps no list of them.
func runAppsMetrics(prog string, args []string, stdout, stderr io.Writer, lookupEnv func(string) (string, bool)) int {
	if rest, wantScraped := splitScrapedFlag(args); wantScraped {
		return runAppsScrapedMetrics(prog, rest, stdout, stderr, lookupEnv)
	}
	if rest, wantRequests := splitRequestsFlag(args); wantRequests {
		return runAppsRequests(prog, rest, stdout, stderr, lookupEnv)
	}
	if rest, wantReplicas := splitByReplicaFlag(args); wantReplicas {
		return runMetricsCommand(prog, rest, stdout, stderr, lookupEnv, replicaMetricsConfig())
	}
	return runMetricsCommand(prog, args, stdout, stderr, lookupEnv, metricsCommandConfig{
		cmdLabel: "apps metrics",
		argLabel: "app name",
		errNoun:  "app",
		usage:    appsMetricsUsage,
		query: func(ctx context.Context, client *Client, name, metric string, from, to time.Time, step time.Duration) (metricsQueryResult, error) {
			res, err := client.QueryAppMetrics(ctx, name, metric, from, to, step)
			return metricsQueryResult{Value: res, Metric: res.Metric, Points: res.Points, Extra: func(w io.Writer) { printMetricMarkers(w, res.Markers, res.Points) }}, err
		},
	})
}

func appsMetricsUsage(prog string) string {
	return fmt.Sprintf(`Usage:
  %[1]s apps metrics <name> --metric NAME [flags]

Queries one metric's time series for an app (the same data the dashboard's
per-app metrics chart reads), aggregated into buckets by --step or, if
omitted, returned as raw unaggregated samples.

Add --by-replica (cpu_percent or memory_usage_bytes) to see each replica of
an app with more than one, instead of the average.

Flags:
%[2]s`, prog, metricsUsageFlags(prog))
}

// printMetricMarkers lists the changes in the queried window under the table.
func printMetricMarkers(w io.Writer, markers []apiclient.MetricMarkerResource, points []apiclient.MetricPointResource) {
	if len(markers) == 0 {
		return
	}
	_, _ = fmt.Fprintln(w, "Changes in window:")
	for _, m := range markers {
		_, _ = fmt.Fprintf(w, "  %s  %-8s  %s  %s  %s%s\n", m.At.Format(time.RFC3339), m.Kind, m.Commit, m.Actor, m.DeployID, deltaAround(m, markers, points))
	}
	_, _ = fmt.Fprintln(w)
}

const (
	deltaMinSamples = 3
	deltaWindow     = 30 * time.Minute
)

// deltaAround compares the average before and after a deploy, stopping at the neighbouring deploys.
func deltaAround(m apiclient.MetricMarkerResource, all []apiclient.MetricMarkerResource, points []apiclient.MetricPointResource) string {
	if m.DeployID == "" {
		return ""
	}
	from, to := m.At.Add(-deltaWindow), m.At.Add(deltaWindow)
	for _, o := range all {
		if o.DeployID == "" {
			continue
		}
		if o.At.Before(m.At) && o.At.After(from) {
			from = o.At
		}
		if o.At.After(m.At) && o.At.Before(to) {
			to = o.At
		}
	}
	var sum [2]float64
	var n [2]int
	for _, p := range points {
		if p.Timestamp.Before(from) || !p.Timestamp.Before(to) {
			continue
		}
		side := 0
		if !p.Timestamp.Before(m.At) {
			side = 1
		}
		sum[side] += p.Value
		n[side]++
	}
	if n[0] < deltaMinSamples || n[1] < deltaMinSamples {
		return ""
	}
	before, after := sum[0]/float64(n[0]), sum[1]/float64(n[1])
	out := fmt.Sprintf("  avg %.4g -> %.4g", before, after)
	if before != 0 {
		out += fmt.Sprintf(" (%+.0f%%)", (after-before)/before*100)
	}
	return out
}
