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

func TestHeldWakeStopsCountingOnceAppIsStarted(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	slept := time.Now().Add(-time.Minute)
	for _, err := range []error{
		db.SaveDesiredService(ctx, DesiredService{Name: "web", Image: "x:1", Port: 80}),
		db.UpdateServiceSuspended(ctx, "web", true),
		db.SetAppSleepIdle(ctx, "web", 10, slept),
		db.SetAppSleeping(ctx, "web", true, slept),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	fail := func(detail string) {
		t.Helper()
		if _, err := db.AddSleepEvent(ctx, SleepEvent{ServiceName: "web", Kind: SleepEventWakeFailed, Detail: detail}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(when, want string) {
		t.Helper()
		failed, err := db.ListFailedWakes(ctx, slept.Add(-time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		got := ""
		if len(failed) > 0 {
			got = failed[0].Detail
		}
		if got != want {
			t.Errorf("%s: failing with %q, want %q", when, got, want)
		}
	}
	held := WakeHeldDetail + ": ask an administrator"
	fail(held)
	check("held", held)
	if err := db.UpdateServiceSuspended(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	check("started by hand", "")
	if err := db.SetAppSleeping(ctx, "web", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceSuspended(ctx, "web", true); err != nil {
		t.Fatal(err)
	}
	check("stopped by hand later", "")
	if err := db.UpdateServiceSuspended(ctx, "web", false); err != nil {
		t.Fatal(err)
	}
	fail("boom")
	check("a real failure of a running app", "boom")
	fail(held)
	check("a held row after a real failure", "boom")
}
