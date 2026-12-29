package statuspage

import (
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestUptimeCountsOnlyShownDays(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	daily := []store.StatusDaily{
		{Day: now.AddDate(0, 0, -UptimeDays).Format("2006-01-02"), Down: 10},
		{Day: now.Format("2006-01-02"), OK: 10},
	}
	_, up := buildBars(daily, now)
	if up == nil || *up != 100 {
		t.Fatalf("uptime = %v, want 100", up)
	}
}

func TestMaintenanceAgesOutByCompletionTime(t *testing.T) {
	now := time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC)
	old := now.Add(-30 * 24 * time.Hour)
	ended := now.Add(-time.Hour)
	incidents := []store.StatusIncident{
		{ID: "long", Kind: MaintenanceKind, Status: StatusCompleted, StartsAt: old, ResolvedAt: &ended},
		{ID: "lapsed", Kind: MaintenanceKind, Status: StatusScheduled, StartsAt: now.Add(-2 * time.Hour), EndsAt: &ended},
		{ID: "stale", Kind: MaintenanceKind, Status: StatusScheduled, StartsAt: old, EndsAt: &old},
	}
	v := assemble(store.StatusPageSettings{}, nil, nil, incidents, nil, nil, now)
	got := map[string]string{}
	for _, m := range v.Maintenance {
		got[m.ID] = m.Status
	}
	if len(got) != 2 || got["long"] != StatusCompleted || got["lapsed"] != StatusCompleted {
		t.Fatalf("maintenance = %v", got)
	}
}
