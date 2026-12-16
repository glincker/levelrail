package store

import (
	"context"
	"testing"
	"time"
)

func TestRolloutObserverAnnouncesEachResultOnce(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	var got []string
	db.SetRolloutObserver(func(_ context.Context, id string) { got = append(got, id) })
	save := func(id string) {
		t.Helper()
		if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: id, ServiceName: id, Image: "web:1", Status: DeployAttemptStatusSucceeded, StartedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	roll := func(app, state string) {
		t.Helper()
		if err := db.RecordRollout(ctx, app, "web:1", state, "sha256:"+state); err != nil {
			t.Fatal(err)
		}
	}
	save("flap")
	for _, state := range []string{RolloutStateMismatch, RolloutStateServing, RolloutStateMismatch, RolloutStateServing, RolloutStateServing} {
		roll("flap", state)
	}
	save("blind")
	if _, err := db.RecordInspectFailure(ctx, "blind", "web:1", InspectFailureReasonPrefix+"down"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordRolloutFailure(ctx, "blind", "web:1", "image pull failed"); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0] != "flap" || got[1] != "blind" {
		t.Fatalf("announced = %v, want flap once and blind once", got)
	}
}
