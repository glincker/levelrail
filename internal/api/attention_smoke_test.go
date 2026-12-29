package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestSmokeAttention_ManualPassClears(t *testing.T) {
	rt, db := newTestRouter(t)
	rt.deployGate = db
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_1", ServiceName: "web", Image: "nginx:1", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	run := store.DeploySmokeRun{
		DeployAttemptID: "dep_1", ServiceName: "web", Trigger: store.SmokeTriggerAuto, Status: store.SmokeFailed,
		Results:    []store.SmokeResult{{Path: "/health", Expected: "200", Outcome: store.SmokeFailed, Code: 500}},
		FinishedAt: time.Now(),
	}
	if _, err := db.RecordSmokeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.smokeAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Detail != "Check /health expected 200, got 500." || items[0].Link != "/apps/web/deploys/dep_1/logs" {
		t.Fatalf("items = %+v", items)
	}
	run.Trigger, run.Status, run.Results = store.SmokeTriggerManual, store.SmokePassed, nil
	if _, err := db.RecordSmokeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if got := rt.smokeAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a passing manual run = %+v", got)
	}
	run.Trigger, run.Status = store.SmokeTriggerManual, store.SmokeFailed
	if _, err := db.RecordSmokeRun(ctx, run); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_2", ServiceName: "web", Image: "nginx:2", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(time.Second),
	}); err != nil {
		t.Fatal(err)
	}
	if got := rt.smokeAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a newer release = %+v", got)
	}
}
