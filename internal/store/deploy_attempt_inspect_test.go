package store

import (
	"context"
	"testing"
	"time"
)

func seedInspectAttempt(t *testing.T, db *DB, id, image, state string, at time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: id, ServiceName: "web", Image: image, Source: DeployAttemptSourceManual, Status: DeployAttemptStatusSucceeded, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if state != "" {
		if err := db.SetDeployAttemptRollout(ctx, id, state); err != nil {
			t.Fatal(err)
		}
	}
}

func attemptOf(t *testing.T, db *DB, id string) *DeployAttempt {
	t.Helper()
	a, err := db.GetDeployAttempt(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRecordInspectFailure_SkipsHealthyHistoryAfterRestart(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedInspectAttempt(t, db, "a1", "img:v1", RolloutStateSuperseded, now.Add(-time.Hour))
	seedInspectAttempt(t, db, "a2", "img:v2", RolloutStateServing, now)
	for _, img := range []string{"img:v1", "img:v2"} {
		id, err := db.RecordInspectFailure(ctx, "web", img, InspectFailureReasonPrefix+"down")
		if err != nil || id != "" {
			t.Fatalf("RecordInspectFailure(%s) = %q, %v, want nothing changed", img, id, err)
		}
	}
	if a := attemptOf(t, db, "a2"); a.Status != DeployAttemptStatusSucceeded || a.RolloutState != RolloutStateServing {
		t.Fatalf("serving attempt changed: %+v", a)
	}
	if a := attemptOf(t, db, "a1"); a.Status != DeployAttemptStatusSucceeded {
		t.Fatalf("superseded attempt changed: %+v", a)
	}
}

func TestInspectFailure_RecoverActsOnTheSameRowNotTheNewest(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	now := time.Now().UTC()
	seedInspectAttempt(t, db, "old", "img:v1", RolloutStateServing, now.Add(-time.Hour))
	seedInspectAttempt(t, db, "x", "img:v2", "", now)
	id, err := db.RecordInspectFailure(ctx, "web", "img:v2", InspectFailureReasonPrefix+"down")
	if err != nil || id != "x" {
		t.Fatalf("RecordInspectFailure = %q, %v, want x", id, err)
	}
	// A newer failed build of the same image must not be the one recovered.
	if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: "newer", ServiceName: "web", Image: "img:v2", Source: DeployAttemptSourceRestart, Status: DeployAttemptStatusFailed, StartedAt: now.Add(time.Minute), Error: "ReadinessFailed"}); err != nil {
		t.Fatal(err)
	}
	for _, track := range []string{"x", ""} {
		if err := db.RecoverInspectFailure(ctx, "web", "img:v2", track, "sha256:9"); err != nil {
			t.Fatal(err)
		}
		if a := attemptOf(t, db, "newer"); a.Status != DeployAttemptStatusFailed {
			t.Fatalf("newer failed attempt recovered: %+v", a)
		}
		a := attemptOf(t, db, "x")
		if a.Status != DeployAttemptStatusSucceeded || a.RolloutState != RolloutStateServing || a.RunningImageID != "sha256:9" || a.Error != "" {
			t.Fatalf("x after recover (%q) = %+v", track, a)
		}
		if old := attemptOf(t, db, "old"); old.RolloutState != RolloutStateSuperseded {
			t.Fatalf("old rollout = %q, want superseded so two rows never serve", old.RolloutState)
		}
		// Back to the failed state, as after a control plane restart lost the id.
		if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET status = 'failed', rollout_state = 'failed', error = ? WHERE id = 'x'`, InspectFailureReasonPrefix+"down"); err != nil {
			t.Fatal(err)
		}
		if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET rollout_state = 'serving' WHERE id = 'old'`); err != nil {
			t.Fatal(err)
		}
	}
}

func TestInspectFailure_RealFailureReplacesItAndBlocksRecovery(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	seedInspectAttempt(t, db, "x", "img:v1", "", time.Now().UTC())
	if _, err := db.RecordInspectFailure(ctx, "web", "img:v1", InspectFailureReasonPrefix+"down"); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordRolloutFailure(ctx, "web", "img:v1", "crash loop"); err != nil {
		t.Fatal(err)
	}
	if got := attemptOf(t, db, "x").Error; got != "crash loop" {
		t.Fatalf("error = %q, want the real failure text", got)
	}
	if err := db.RecoverInspectFailure(ctx, "web", "img:v1", "x", ""); err != nil {
		t.Fatal(err)
	}
	if got := attemptOf(t, db, "x").Status; got != DeployAttemptStatusFailed {
		t.Fatalf("status = %q, a real failure must stay failed", got)
	}

	seedInspectAttempt(t, db, "y", "img:v2", "", time.Now().UTC().Add(time.Hour))
	if _, err := db.RecordInspectFailure(ctx, "web", "img:v2", InspectFailureReasonPrefix+"down"); err != nil {
		t.Fatal(err)
	}
	if ok, err := db.FailDeployAttemptWithReason(ctx, "y", "Crash", "exited"); err != nil || !ok {
		t.Fatalf("FailDeployAttemptWithReason = %v, %v, want it to replace the inspect failure", ok, err)
	}
	if got := attemptOf(t, db, "y").Error; got != "exited" {
		t.Fatalf("error = %q, want exited", got)
	}
}
