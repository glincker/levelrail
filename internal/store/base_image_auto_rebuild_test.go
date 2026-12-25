package store

import (
	"context"
	"testing"
	"time"
)

func TestBaseImageAutoRebuild(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	run := BaseImageAutoRebuild{AppName: "web", Status: BaseRebuildRunning, Target: "a@b", AttemptID: "d2", RollbackAttemptID: "d1", StartedAt: at}

	if err := db.SaveBaseImageAutoRebuildRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if rows, err := db.ListBaseImageAutoRebuilds(ctx); err != nil || len(rows) != 0 {
		t.Fatalf("a run must not create a row for an app that never opted in: %+v, %v", rows, err)
	}
	if err := db.SetBaseImageAutoRebuild(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveBaseImageAutoRebuildRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := db.SetBaseImageAutoRebuild(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetBaseImageAutoRebuild(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if got != run {
		t.Fatalf("turning it off must keep the run: %+v", got)
	}

	if err := db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "img:1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteDesiredService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	if got, err := db.GetBaseImageAutoRebuild(ctx, "web"); err != nil || got != (BaseImageAutoRebuild{AppName: "web"}) {
		t.Fatalf("a new app of the same name inherited the opt-in: %+v, %v", got, err)
	}
}
