package store

import (
	"context"
	"reflect"
	"testing"
	"time"
)

func TestDeploySmokeSettingsAndRuns(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()

	none, err := db.GetDeploySmokeSettings(ctx, "web")
	if err != nil || none.Enabled || len(none.Checks) != 0 || none.OnFailure != SmokeOnFailureNotify {
		t.Fatalf("no row = %+v, %v, want disabled", none, err)
	}
	attempts, timeout := 2, 1500*time.Millisecond
	want := DeploySmokeSettings{
		ServiceName: "web", Enabled: true, OnFailure: SmokeOnFailureRollback, Attempts: &attempts, Timeout: &timeout,
		Checks: []SmokeCheck{{Path: "/health", Status: "200"}},
	}
	if err := db.SaveDeploySmokeSettings(ctx, want); err != nil {
		t.Fatal(err)
	}
	got, err := db.GetDeploySmokeSettings(ctx, "web")
	if err != nil || got.UpdatedAt.IsZero() {
		t.Fatalf("saved = %+v, %v", got, err)
	}
	got.UpdatedAt = time.Time{}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("saved = %+v, want %+v", got, want)
	}

	run := DeploySmokeRun{DeployAttemptID: "dep_1", ServiceName: "web", Trigger: SmokeTriggerAuto, Status: SmokeFailed, Attempts: 2, FinishedAt: time.Now()}
	record := func(trigger, status string) bool {
		t.Helper()
		run.Trigger, run.Status = trigger, status
		stored, err := db.RecordSmokeRun(ctx, run)
		if err != nil {
			t.Fatal(err)
		}
		return stored
	}
	if !record(SmokeTriggerAuto, SmokeFailed) || record(SmokeTriggerAuto, SmokePassed) {
		t.Fatal("the first automatic verdict must be the only one")
	}
	if !record(SmokeTriggerManual, SmokeFailed) || !record(SmokeTriggerManual, SmokePassed) {
		t.Fatal("a manual run must replace the last one")
	}
	runs, err := db.ListSmokeRuns(ctx, "dep_1")
	if err != nil || len(runs) != 2 || runs[0].Status != SmokeFailed || runs[1].Status != SmokePassed {
		t.Fatalf("runs = %+v, %v", runs, err)
	}
	if err := db.DeleteDeployAttempts(ctx, []string{"dep_1"}); err != nil {
		t.Fatal(err)
	}
	if runs, _ := db.ListSmokeRuns(ctx, "dep_1"); len(runs) != 0 {
		t.Fatalf("runs outlive their deploy: %+v", runs)
	}
}
