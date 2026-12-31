package store

import (
	"reflect"
	"testing"
	"time"
)

func TestGetSleepStatsBatchMatchesSingle(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC()
	day := 24 * time.Hour
	for _, name := range []string{"old", "cycled"} {
		if err := db.SetAppSleepIdle(ctx, name, 30, now.Add(-90*day)); err != nil {
			t.Fatal(err)
		}
	}
	for _, e := range []SleepEvent{
		{ServiceName: "old", Kind: SleepEventSlept, At: now.Add(-60 * day)},
		{ServiceName: "cycled", Kind: SleepEventSlept, At: now.Add(-3 * day)},
		{ServiceName: "cycled", Kind: SleepEventWoke, At: now.Add(-2 * day), Reason: "request"},
	} {
		if _, err := db.AddSleepEvent(ctx, e); err != nil {
			t.Fatal(err)
		}
	}
	names := []string{"old", "cycled", "never"}
	got, err := db.GetSleepStatsBatch(ctx, names, now)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		want, err := db.GetSleepStats(ctx, name, now)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got[name], want) {
			t.Errorf("%s: batch %+v, single %+v", name, got[name], want)
		}
	}
}
