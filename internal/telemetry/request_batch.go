package telemetry

import (
	"context"
	"fmt"
	"time"
)

// ErrorShare is an app's first non-empty request bucket: its volume and 5xx share.
type ErrorShare struct {
	Requests     float64
	ErrorRate5xx float64
}

// QueryErrorShareBatch returns, per app with traffic, the same Requests and ErrorRate5xx that the first
// point of QueryRequests reports, using one grouped read for all apps. Apps without traffic are absent.
func QueryErrorShareBatch(ctx context.Context, q ManyMetricsQuerier, apps []string, from, to time.Time, step time.Duration) (map[string]ErrorShare, error) {
	// ref: 3571091f9266
	if step < MinRequestStep {
		step = MinRequestStep
	}
	ids := make([]string, len(apps))
	byID := make(map[string]string, len(apps))
	for i, a := range apps {
		ids[i] = "service:" + a
		byID[ids[i]] = a
	}
	samples, err := q.QueryMetricsMany(ctx, ids, []string{MetricHTTPRequests, MetricHTTPResponses5xx}, from, to)
	if len(samples) == 0 && err != nil {
		return nil, fmt.Errorf("telemetry: batch error share: %w", err)
	}
	type key struct {
		app string
		idx int64
	}
	reqs := map[key]float64{}
	errs5 := map[key]float64{}
	first := map[string]int64{}
	for _, s := range samples {
		app, ok := byID[s.ResourceID]
		if !ok {
			continue
		}
		k := key{app, int64(s.Timestamp.Sub(from) / step)}
		switch s.Metric {
		case MetricHTTPRequests:
			reqs[k] += s.Value
		case MetricHTTPResponses5xx:
			errs5[k] += s.Value
		}
	}
	for k, total := range reqs {
		if total <= 0 {
			continue
		}
		if cur, ok := first[k.app]; !ok || k.idx < cur {
			first[k.app] = k.idx
		}
	}
	out := make(map[string]ErrorShare, len(first))
	for app, idx := range first {
		k := key{app, idx}
		out[app] = ErrorShare{Requests: reqs[k], ErrorRate5xx: errs5[k] / reqs[k]}
	}
	return out, err
}
