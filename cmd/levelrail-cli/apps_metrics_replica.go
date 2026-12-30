package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"text/tabwriter"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func splitByReplicaFlag(args []string) ([]string, bool) {
	// ref: 789627ed4fdb
	rest := make([]string, 0, len(args))
	found := false
	for _, a := range args {
		if a == "--by-replica" || a == "-by-replica" {
			found = true
			continue
		}
		rest = append(rest, a)
	}
	return rest, found
}

func replicaMetricsConfig() metricsCommandConfig {
	return metricsCommandConfig{
		cmdLabel: "apps metrics",
		argLabel: "app name",
		errNoun:  "app",
		usage:    appsMetricsUsage,
		query: func(ctx context.Context, client *Client, name, metric string, from, to time.Time, step time.Duration) (metricsQueryResult, error) {
			res, err := client.QueryAppReplicaMetrics(ctx, name, metric, from, to, step)
			return metricsQueryResult{Value: res, Metric: res.Metric, Replicas: append([]apiclient.ReplicaMetricSeries{}, res.Replicas...)}, err
		},
	}
}

func printReplicaMetricsHuman(out io.Writer, metric string, series []apiclient.ReplicaMetricSeries) {
	_, _ = fmt.Fprintf(out, "metric: %s\n", metric)
	if len(series) == 0 {
		_, _ = fmt.Fprintln(out, "no per replica data in range (only apps with more than one replica store it)")
		return
	}
	tw := tabwriter.NewWriter(termWriter(out), 0, 2, 2, ' ', 0)
	_, _ = fmt.Fprintln(tw, "REPLICA\tTIMESTAMP\tVALUE\tCOUNT")
	for _, s := range series {
		for _, p := range s.Points {
			_, _ = fmt.Fprintf(tw, "%d\t%s\t%s\t%d\n", s.Replica, p.Timestamp.Format(time.RFC3339), strconv.FormatFloat(p.Value, 'g', -1, 64), p.Count)
		}
	}
	_ = tw.Flush()
}
