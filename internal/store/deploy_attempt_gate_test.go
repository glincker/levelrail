package store

import (
	"context"
	"testing"
	"time"
)

func TestDeployAttemptGateBlocked_ClearsForATagOnlyAfterALaterSuccess(t *testing.T) {
	db := openTestDB(t)
	ctx, base := context.Background(), time.Now().UTC().Truncate(time.Second)
	add := func(id, status string, start, end int) {
		t.Helper()
		if err := db.SaveDeployAttempt(ctx, DeployAttempt{ID: id, ServiceName: "web", Image: "web:1", Status: DeployAttemptStatusRunning, StartedAt: base.Add(time.Duration(start) * time.Second)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(ctx, id, status, base.Add(time.Duration(end)*time.Second), ""); err != nil {
			t.Fatal(err)
		}
	}
	check := func(id string, want bool) {
		t.Helper()
		if got, err := db.DeployAttemptGateBlocked(ctx, id); err != nil || got != want {
			t.Errorf("%s blocked = %v, %v, want %v", id, got, err, want)
		}
	}
	add("dep_a", DeployAttemptStatusFailed, 0, 20)
	add("dep_b", DeployAttemptStatusSucceeded, 10, 15)
	check("dep_b", false)
	if err := db.SetDeployAttemptGateBlocked(ctx, "dep_a", true); err != nil {
		t.Fatal(err)
	}
	check("dep_b", true)
	add("dep_c", DeployAttemptStatusSucceeded, 30, 40)
	check("dep_a", true)
	check("dep_b", false)
	check("dep_c", false)
}
