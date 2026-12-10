package telemetry

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func TestQueryErrorShareBatchMatchesQueryRequests(t *testing.T) {
	db := newTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC().Truncate(time.Second)
	var samples []Sample
	for i := 0; i < 12; i++ {
		id := fmt.Sprintf("service:app%d", i)
		if i%4 == 3 {
			continue // no traffic
		}
		for j := 0; j < 3; j++ {
			ts := now.Add(-time.Duration(30+j*20) * time.Second)
			samples = append(samples,
				Sample{ResourceID: id, Metric: MetricHTTPRequests, Timestamp: ts, Value: float64(10 * (i + 1))},
				Sample{ResourceID: id, Metric: MetricHTTPResponses5xx, Timestamp: ts, Value: float64(i % 3 * 2)},
			)
		}
	}
	if err := db.WriteSamples(ctx, samples); err != nil {
		t.Fatalf("WriteSamples: %v", err)
	}
	apps := make([]string, 12)
	for i := range apps {
		apps[i] = fmt.Sprintf("app%d", i)
	}
	fed := NewLocalFederator(db)
	window := 5 * time.Minute
	from := now.Add(-window)
	got, err := QueryErrorShareBatch(ctx, fed, apps, from, now, window+time.Second)
	if err != nil {
		t.Fatalf("batch: %v", err)
	}
	for _, app := range apps {
		pts, err := QueryRequests(ctx, fed, app, from, now, window+time.Second)
		if err != nil {
			t.Fatalf("QueryRequests %s: %v", app, err)
		}
		sh, has := got[app]
		if len(pts) == 0 {
			if has {
				t.Errorf("%s: batch reported traffic, per-app reported none", app)
			}
			continue
		}
		if !has || sh.Requests != pts[0].Requests || sh.ErrorRate5xx != pts[0].ErrorRate5xx {
			t.Errorf("%s: batch %+v != per-app %+v", app, sh, pts[0])
		}
	}
}
