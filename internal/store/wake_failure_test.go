package store

import (
	"context"
	"testing"
	"time"
)

func TestRecordWakeFailure_OncePerWake(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	woke := time.Now()

	added, err := db.RecordWakeFailure(ctx, "web", "exit 1", woke)
	if err != nil || added {
		t.Fatalf("without a wake: added=%v err=%v, want nothing", added, err)
	}
	if _, err := db.AddSleepEvent(ctx, SleepEvent{ServiceName: "web", Kind: SleepEventWoke, At: woke, Reason: SleepReasonRequest}); err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		added, err = db.RecordWakeFailure(ctx, "web", "exit 1", woke)
		if err != nil || added != want {
			t.Fatalf("call %d: added=%v err=%v, want %v", i, added, err, want)
		}
	}
	events, err := db.ListSleepEvents(ctx, "web", time.Time{}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || events[0].Kind != SleepEventWakeFailed || events[0].Reason != SleepReasonRequest || events[0].Detail != "exit 1" {
		t.Fatalf("events = %+v", events)
	}
}

func TestRecordRolloutFailure_KeepsServedAttempt(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: "dep_served", ServiceName: "web", Image: "web:1", Status: DeployAttemptStatusSucceeded, StartedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordRollout(ctx, "web", "web:1", RolloutStateServing, "sha256:a"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordRolloutFailure(ctx, "web", "web:1", "no published tcp port"); err != nil {
		t.Fatal(err)
	}
	if err := db.MarkRolloutFailureReason(ctx, "web", "web:1", "ReadinessFailed"); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetDeployAttempt(ctx, "dep_served")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != DeployAttemptStatusSucceeded || got.RolloutState != RolloutStateServing || got.Error != "" || got.Reason != "" {
		t.Fatalf("served attempt was rewritten: %+v", got)
	}
}
