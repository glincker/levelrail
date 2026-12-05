package incident

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestAlertSyncLifecycle(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now().UTC()
	since := now
	rules := []alerting.Rule{
		{ID: "r1", Name: "disk", ResourceID: "service:web", Severity: alerting.SeverityCritical, Enabled: true, Firing: true, FiringSince: &since},
		{ID: "r2", Name: "cpu", ResourceID: "service:api", Severity: alerting.SeverityCritical, Enabled: true, Firing: true, FiringSince: &since},
		{ID: "r3", Name: "warn", ResourceID: "service:api", Severity: "warning", Enabled: true, Firing: true},
	}
	policy := AlertPolicy{PerHour: 1}
	a := &AlertSync{Config: Config{ReopenWindow: time.Minute, OpenMax: 10}, Store: db,
		Rules:  func(context.Context) ([]alerting.Rule, error) { return rules, nil },
		Policy: func(context.Context) AlertPolicy { return policy },
		Now:    func() time.Time { return now }}
	sweep := func(want int) []store.InternalStatusIncident {
		t.Helper()
		if err := a.Sweep(ctx); err != nil {
			t.Fatal(err)
		}
		got, err := db.ListInternalStatusIncidents(ctx, 50)
		if err != nil || len(got) != want {
			t.Fatalf("incidents = %d, want %d (%v)", len(got), want, err)
		}
		return got
	}
	sweep(0)
	policy.Enabled = true
	sweep(1)
	got := sweep(1)
	if got[0].Published || got[0].SourceRef != AlertRef("r1", "web") {
		t.Fatalf("incident = %+v", got[0])
	}
	if err := db.SetStatusIncidentInternalState(ctx, got[0].ID, store.IncidentStateResolved, "u", now.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if got = sweep(1); got[0].InternalState != store.IncidentStateResolved {
		t.Fatal("a person's resolve was undone")
	}
	now = now.Add(2 * time.Hour)
	later := now
	rules[0].FiringSince = &later
	sweep(2)
	rules[0].Firing = false
	policy.Enabled = false
	for _, i := range sweep(2) {
		if i.InternalState != store.IncidentStateResolved {
			t.Fatalf("not resolved: %+v", i)
		}
	}
}
