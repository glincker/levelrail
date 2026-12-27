package api

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

func TestDeployOutcomeEvents(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_1", ServiceName: "web", Image: "app:v1", CommitSHA: "abc", Status: store.DeployAttemptStatusRunning, StartedAt: time.Now(),
		Snapshot: store.NewDeployAttemptSnapshot(store.DesiredService{Name: "web", Env: map[string]string{"TOKEN": "s3cret-env"}}),
	}); err != nil {
		t.Fatal(err)
	}
	events := &captureEvents{}
	rt.eventWebhooks = events

	rt.emitDeployOutcome(ctx, alerting.DeployOutcome{AppName: "web", Succeeded: true})
	rt.emitDeployOutcome(ctx, alerting.DeployOutcome{AppName: "web", AttemptID: "dep_1", Succeeded: true})
	rt.emitDeployOutcome(ctx, alerting.DeployOutcome{AppName: "web", AttemptID: "dep_1", Error: "raw-build-log", LogLines: []string{"raw-build-log"}})
	rt.emitDeployOutcome(ctx, alerting.DeployOutcome{AppName: "web", AttemptID: "dep_1", RolledBackTo: "dep_0", Reason: "Crashloop"})

	got := events.json(t)
	want := []string{"deploys.succeeded", "deploys.failed", "deploys.rolled_back"}
	if len(events.got) != len(want) {
		t.Fatalf("events = %s, want %d", got, len(want))
	}
	for i, typ := range want {
		if events.got[i].Type != typ {
			t.Errorf("event %d type = %q, want %q", i, events.got[i].Type, typ)
		}
	}
	for _, leak := range []string{"s3cret-env", "raw-build-log"} {
		if strings.Contains(got, leak) {
			t.Errorf("events leak %q: %s", leak, got)
		}
	}
	if events.got[2].Data["rolled_back_to"] != "dep_0" {
		t.Errorf("rolled_back_to = %v", events.got[2].Data["rolled_back_to"])
	}
}
