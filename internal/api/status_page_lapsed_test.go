package api

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func TestStatusIncidentResourceReportsPastMaintenanceCompleted(t *testing.T) {
	past, future := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	for _, tt := range []struct {
		ends time.Time
		want string
	}{{past, statuspage.StatusCompleted}, {future, statuspage.StatusScheduled}} {
		got := toStatusIncidentResource(store.StatusIncident{Kind: statuspage.MaintenanceKind,
			Status: statuspage.StatusScheduled, StartsAt: past.Add(-time.Hour), EndsAt: &tt.ends})
		if got.Status != tt.want {
			t.Errorf("status = %q, want %q", got.Status, tt.want)
		}
	}
}
