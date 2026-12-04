package store

import (
	"context"
	"testing"
	"time"
)

func TestDatabaseSleepStateAndEvents(t *testing.T) {
	ctx := context.Background()
	db := openTestDB(t)
	if err := db.SaveDesiredDatabase(ctx, DesiredDatabase{Name: "shared", Engine: EnginePostgres, Version: "16"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)

	got, err := db.GetDatabaseSleep(ctx, "shared")
	if err != nil || got.Sleeping {
		t.Fatalf("fresh state = %+v, %v", got, err)
	}
	if slept, err := db.SleepDatabase(ctx, "shared", false, now); err != nil || !slept {
		t.Fatalf("sleep = %v, %v", slept, err)
	}
	if got, _ = db.GetDatabaseSleep(ctx, "shared"); !got.Sleeping || !got.Since.Equal(now) {
		t.Fatalf("after sleep = %+v", got)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "shared", false); err != nil {
		t.Fatal(err)
	}
	if got, _ = db.GetDatabaseSleep(ctx, "shared"); got.Sleeping {
		t.Fatalf("starting the database must end its sleep: %+v", got)
	}

	if _, err := db.SleepDatabase(ctx, "shared", false, now); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "shared", true); err != nil {
		t.Fatal(err)
	}
	if got, _ = db.GetDatabaseSleep(ctx, "shared"); got.Sleeping {
		t.Fatalf("a plain stop must end the sleep: %+v", got)
	}
	if slept, err := db.SleepDatabase(ctx, "shared", false, now); err != nil || slept {
		t.Fatalf("a stopped database must not fall asleep: %v, %v", slept, err)
	}
	if woke, err := db.WakeDatabase(ctx, "shared"); err != nil || woke {
		t.Fatalf("wake must leave a stopped database alone: %v, %v", woke, err)
	}
	if err := db.UpdateDatabaseSuspended(ctx, "shared", false); err != nil {
		t.Fatal(err)
	}
	if _, err := db.SleepDatabase(ctx, "shared", false, now); err != nil {
		t.Fatal(err)
	}
	if woke, err := db.WakeDatabase(ctx, "shared"); err != nil || !woke {
		t.Fatalf("wake = %v, %v", woke, err)
	}
	if got, _ = db.GetDatabaseSleep(ctx, "shared"); got.Sleeping {
		t.Fatalf("wake left the mark: %+v", got)
	}

	for _, kind := range []string{SleepResourceApp, SleepResourceDatabase} {
		if _, err := db.AddSleepEvent(ctx, SleepEvent{ResourceKind: kind, ServiceName: "shared", Kind: SleepEventSlept}); err != nil {
			t.Fatal(err)
		}
	}
	apps, err := db.ListSleepEvents(ctx, "shared", time.Time{}, 10)
	if err != nil || len(apps) != 1 || apps[0].ResourceKind != SleepResourceApp {
		t.Fatalf("app events = %+v, %v", apps, err)
	}
	dbs, err := db.ListDatabaseSleepEvents(ctx, "shared", time.Time{}, 10)
	if err != nil || len(dbs) != 1 || dbs[0].ResourceKind != SleepResourceDatabase {
		t.Fatalf("database events = %+v, %v", dbs, err)
	}

	if err := db.DeleteDesiredDatabase(ctx, "shared"); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM database_sleep`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("rows after delete = %d, %v", n, err)
	}
}
