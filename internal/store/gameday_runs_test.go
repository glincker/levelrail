package store

import (
	"context"
	"testing"
)

func TestGameDayRuns_HistoryOrderAndLatestFinished(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	for _, r := range []GameDayRun{
		{ID: "gd-1", State: "passed", StartedAt: "2026-12-01T00:00:00Z", Report: "{}"},
		{ID: "gd-3", State: "running", StartedAt: "2026-12-03T00:00:00Z", Report: "{}"},
		{ID: "gd-2", State: "failed", StartedAt: "2026-12-02T00:00:00Z", Report: "{}"},
	} {
		if err := db.SaveGameDayRun(ctx, r); err != nil {
			t.Fatal(err)
		}
	}
	runs, err := db.ListGameDayRuns(ctx, 2)
	if err != nil || len(runs) != 2 || runs[0].ID != "gd-3" || runs[1].ID != "gd-2" {
		t.Fatalf("runs = %+v err %v", runs, err)
	}
	latest, err := db.LatestGameDayRun(ctx)
	if err != nil || latest.ID != "gd-2" {
		t.Fatalf("latest = %+v err %v, want the newest finished run", latest, err)
	}
}
