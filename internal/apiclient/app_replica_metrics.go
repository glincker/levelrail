package apiclient

import (
	"context"
	"net/url"
	"time"
)

// ReplicaMetricSeries is one replica slot's points.
type ReplicaMetricSeries struct {
	Replica int                   `json:"replica"`
	Points  []MetricPointResource `json:"points"`
}

// AppReplicaMetricsResource is GET /api/v1/apps/{name}/metrics?by=replica.
type AppReplicaMetricsResource struct {
	Metric   string                `json:"metric"`
	Replicas []ReplicaMetricSeries `json:"replicas,omitempty"`
}

// QueryAppReplicaMetrics reads one app metric split by replica slot.
func (c *Client) QueryAppReplicaMetrics(ctx context.Context, name, metric string, from, to time.Time, step time.Duration) (AppReplicaMetricsResource, error) {
	// ref: e8cf36f7d678
	q := url.Values{}
	q.Set("by", "replica")
	q.Set("metric", metric)
	q.Set("from", from.UTC().Format(time.RFC3339))
	q.Set("to", to.UTC().Format(time.RFC3339))
	if step > 0 {
		q.Set("step", step.String())
	}
	return getJSON[AppReplicaMetricsResource](ctx, c, "/api/v1/apps/"+PathEscape(name)+"/metrics?"+q.Encode())
}
