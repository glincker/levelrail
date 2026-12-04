package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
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
