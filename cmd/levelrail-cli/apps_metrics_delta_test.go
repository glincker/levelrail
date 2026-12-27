package main

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestDeltaAround(t *testing.T) {
	at := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	m := apiclient.MetricMarkerResource{At: at, DeployID: "d1"}
	var points []apiclient.MetricPointResource
	for i := -3; i < 3; i++ {
		v := 10.0
		if i >= 0 {
			v = 30
		}
		points = append(points, apiclient.MetricPointResource{Timestamp: at.Add(time.Duration(i) * time.Minute), Value: v})
	}
	if got := deltaAround(m, []apiclient.MetricMarkerResource{m}, points); got != "  avg 10 -> 30 (+200%)" {
		t.Fatalf("got %q", got)
	}
	if got := deltaAround(m, nil, points[:4]); got != "" {
		t.Fatalf("too few readings should be silent, got %q", got)
	}
}
