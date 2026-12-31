package store

import (
	"context"
	"errors"
	"testing"
)

func TestProjectDrills_OneAtATimeAndInterrupted(t *testing.T) {
	t.Parallel()
	db := openTestDB(t)
	ctx := context.Background()
	d := ProjectDrill{ID: "d1", ProjectID: "p1", Trigger: "manual", StartedBy: "a", StartedAt: "2026-12-30T00:00:00Z",
		Items: []ProjectDrillItem{{Kind: "app", Name: "web", State: DrillItemWaiting}}}
	if err := db.CreateProjectDrill(ctx, d, 10); err != nil {
		t.Fatal(err)
	}
	other := d
	other.ID, other.ProjectID = "d2", "p2"
	if err := db.CreateProjectDrill(ctx, other, 10); !errors.Is(err, ErrProjectDrillRunning) {
		t.Fatalf("second drill: %v", err)
	}
	if err := db.InterruptProjectDrills(ctx, "2026-12-30T01:00:00Z"); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetProjectDrill(ctx, "p1", "d1")
	if err != nil {
		t.Fatal(err)
	}
	it := got.Items[0]
	if got.Status != ProjectDrillInterrupted || it.State != DrillItemNotProven || it.ReasonCode != "interrupted" || it.RestoreMS != nil {
		t.Fatalf("drill = %+v", got)
	}
	if err := db.CreateProjectDrill(ctx, other, 10); err != nil {
		t.Fatalf("after interrupt: %v", err)
	}
}
