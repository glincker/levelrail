package store

import (
	"context"
	"testing"
	"time"
)

func TestWakeFailureNotedOncePerEpisode(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SetAppSleepIdle(ctx, "web", 10, time.Now()); err != nil {
		t.Fatal(err)
	}
	add := func(kind string) int64 {
		id, err := db.AddSleepEvent(ctx, SleepEvent{ServiceName: "web", Kind: kind, Detail: "boom"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(wantEvents, wantFailing int) {
		t.Helper()
		ev, err := db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{AppEventWakeFailed}, 10)
		if err != nil {
			t.Fatal(err)
		}
		failed, err := db.ListFailedWakes(ctx, time.Now().Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		if len(ev) != wantEvents || len(failed) != wantFailing {
			t.Fatalf("events=%d failing=%d, want %d and %d", len(ev), len(failed), wantEvents, wantFailing)
		}
	}
	add(SleepEventWakeFailed)
	add(SleepEventWoke)
	add(SleepEventWakeFailed)
	check(1, 1)
	if err := db.SetSleepEventLatency(ctx, add(SleepEventWoke), 5); err != nil {
		t.Fatal(err)
	}
	check(1, 0)
	add(SleepEventWakeFailed)
	check(2, 1)
}
