package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestRowBatchLookupsMatchSingleReads(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"a", "b"} {
		must(db.SaveDesiredService(ctx, DesiredService{Name: name, Image: "nginx:1"}))
		must(db.SaveGitSource(ctx, GitSource{ServiceName: name, RepoURL: "https://github.com/acme/" + name, Branch: "main"}))
		must(db.SetAppSchedule(ctx, name, "0 3 * * *", "main", "UTC", true))
		for i := range 3 {
			at := time.Date(2026, 1, 1+i, 0, 0, 0, 0, time.UTC)
			must(db.RecordAppScheduleHistory(ctx, AppScheduleHistoryEntry{ServiceName: name, ScheduledFor: at, FiredAt: at, Status: AppScheduleHistoryFired}))
		}
		for _, attempt := range []string{"old_" + name, "new_" + name} {
			must(db.AppendDatabaseProvisionEvent(ctx, DatabaseProvisionEvent{Database: name, AttemptID: attempt, Step: "ready", Status: "done"}))
		}
	}
	must(db.SetGitSourceBuildInputs(ctx, "a", map[string]string{"K": "v"}, []string{"S"}))

	sources, err := db.ListFullGitSources(ctx)
	must(err)
	if len(sources) != 2 {
		t.Fatalf("sources = %d, want 2", len(sources))
	}
	for _, got := range sources {
		want, err := db.GetGitSource(ctx, got.ServiceName)
		must(err)
		if !reflect.DeepEqual(got, *want) {
			t.Fatalf("source = %+v, want %+v", got, *want)
		}
	}

	names := []string{"a", "b", "none"}
	history, err := db.ListAppScheduleHistoryForServices(ctx, names, 2)
	must(err)
	attempts, err := db.LatestDatabaseProvisionAttempts(ctx, names)
	must(err)
	for _, name := range names {
		wantHistory, err := db.ListAppScheduleHistory(ctx, name, 2)
		must(err)
		if !reflect.DeepEqual(history[name], wantHistory) {
			t.Fatalf("history %s = %+v, want %+v", name, history[name], wantHistory)
		}
		id, events, err := db.LatestDatabaseProvisionAttempt(ctx, name)
		must(err)
		if got := attempts[name]; got.AttemptID != id || !reflect.DeepEqual(got.Events, events) {
			t.Fatalf("attempt %s = %+v, want %s %+v", name, got, id, events)
		}
	}
}
