package store

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestAppCommandsKeepNewestRuns(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	c := AppCommand{ID: "c1", App: "web", Name: "seed", Command: "make seed", Confirm: true, RunAbility: "root", UpdatedAt: time.Now()}
	if err := db.SaveAppCommand(ctx, c); err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for i, id := range []string{"r1", "r2", "r3"} {
		at := start.Add(time.Duration(i) * time.Minute)
		if err := db.SaveAppCommandRun(ctx, AppCommandRun{ID: id, App: "web", Name: "seed", StartedAt: at, FinishedAt: at}, 2); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := db.ListAppCommandRuns(ctx, "web", "seed", 10)
	if err != nil || len(runs) != 2 || runs[0].ID != "r3" {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	if err := db.DeleteAppCommand(ctx, "web", "seed"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetAppCommand(ctx, "web", "seed"); !errors.Is(err, ErrAppCommandNotFound) {
		t.Fatalf("after delete: %v", err)
	}
}
