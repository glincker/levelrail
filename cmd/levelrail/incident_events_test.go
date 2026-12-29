package main

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/eventhook/eventtypes"
	"github.com/glincker/levelrail/internal/statuspage"
	"github.com/glincker/levelrail/internal/store"
)

func TestEventedIncidentsAnnounceIdsOnly(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	var sent []string
	e := eventedIncidents{DB: db, emit: func(typ string, data map[string]any) {
		if data["incident_id"] != "si_1" || data["source"] != "alert" || len(data) != 3 {
			t.Errorf("%s data = %v", typ, data)
		}
		sent = append(sent, typ)
	}}
	now := time.Now().UTC()
	err = e.CreateInternalStatusIncident(ctx, store.InternalStatusIncident{
		StatusIncident: store.StatusIncident{ID: "si_1", Kind: statuspage.IncidentKind, Title: "secret log line",
			Status: statuspage.StatusInvestigating, Impact: statuspage.ImpactNone, StartsAt: now},
		StatusIncidentInternal: store.StatusIncidentInternal{Source: "alert", SourceRef: "r1", InternalState: store.IncidentStateTriggered},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{store.IncidentStateAcknowledged, store.IncidentStateResolved} {
		if err := e.SetStatusIncidentInternalState(ctx, "si_1", state, "system", now); err != nil {
			t.Fatal(err)
		}
	}
	if want := []string{eventtypes.IncidentOpened, eventtypes.IncidentResolved}; !slices.Equal(sent, want) {
		t.Fatalf("sent = %v, want %v", sent, want)
	}
}
