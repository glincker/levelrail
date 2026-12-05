package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/telemetry"
)

func TestDatabaseHealthFiguresAvailability(t *testing.T) {
	rt := &Router{}
	for _, c := range []struct {
		d    store.DesiredDatabase
		want string
	}{
		{store.DesiredDatabase{Name: "a", Engine: store.EnginePostgres}, figuresUnknown},
		{store.DesiredDatabase{Name: "b", Engine: store.EnginePostgres, Suspended: true}, figuresSuspended},
		{store.DesiredDatabase{Name: "c", Engine: "redis"}, figuresUnsupported},
	} {
		got := rt.healthFiguresResponse(context.Background(), c.d, time.Now())
		if got.Availability != c.want || got.CacheHitPercent != nil || got.LongRunningQueries != nil || got.ConnectionsUsed != nil {
			t.Errorf("%s: %+v", c.d.Name, got)
		}
	}
}

type staleTelemetry struct {
	TelemetryQuerier
	at time.Time
}

func (s staleTelemetry) QueryMetrics(_ context.Context, _, metric string, from, to time.Time) ([]telemetry.Sample, error) {
	if s.at.Before(from) || s.at.After(to) || metric != telemetry.MetricDBConnMax {
		return nil, nil
	}
	return []telemetry.Sample{{Timestamp: s.at, Value: 100}}, nil
}

func (s staleTelemetry) LatestByMetric(context.Context, string) ([]telemetry.Sample, error) {
	return []telemetry.Sample{{ResourceID: "database:a", Timestamp: s.at, Value: 100}}, nil
}

func TestDatabaseFigureStaleKeepsLastKnown(t *testing.T) {
	now := time.Now()
	rt := &Router{telemetry: staleTelemetry{at: now.Add(-time.Hour)}}
	d := store.DesiredDatabase{Name: "a", Engine: store.EnginePostgres}
	f := rt.databaseFigures(context.Background(), d, now)
	if !f.stale || f.last == nil || f.last.connMax != 100 || f.connMax != 0 {
		t.Fatalf("stale figures: %+v", f)
	}
	if old := rt.databaseFigures(context.Background(), d, now.Add(2*dbFigureStaleHorizon)); old.stale {
		t.Fatal("a database silent past the horizon is not stale")
	}
}
