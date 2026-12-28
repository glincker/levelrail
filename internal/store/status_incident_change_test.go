package store

import (
	"context"
	"testing"
	"time"
)

// Monitor and alert openers write through the store, so the store itself must report the change.
func TestStatusIncidentWritesNoteIncidentChanges(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	var seen []ChangeKind
	db.SetChangeNotifier(func(k ChangeKind) { seen = append(seen, k) })

	var in InternalStatusIncident
	in.Source, in.InternalState = "monitor", IncidentStateTriggered
	in.ID, in.Kind, in.Title, in.Status, in.Impact, in.StartsAt = "inc_note", "incident", "Down", "investigating", "minor", time.Now()
	if err := db.CreateInternalStatusIncident(ctx, in); err != nil {
		t.Fatal(err)
	}
	if err := db.SetStatusIncidentInternalState(ctx, in.ID, IncidentStateResolved, "system", time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 2 || seen[0] != ChangeIncidents || seen[1] != ChangeIncidents {
		t.Fatalf("notes = %v, want two incident changes", seen)
	}
}
