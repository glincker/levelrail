package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestScheduledDeployAttention_MissedClearsOnDeploy(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatal(err)
	}
	due := time.Now().Add(-time.Hour)
	d, err := db.CreateScheduledDeploy(ctx, store.ScheduledDeploy{
		ServiceName: "web", Kind: store.ScheduledDeployKindImage, Image: "nginx:2", RunAt: due,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.ClaimScheduledDeploy(ctx, d.ID, d.UpdatedAt, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishScheduledDeploy(ctx, d.ID, store.ScheduledDeployMissed, "server was down", "", time.Now()); err != nil {
		t.Fatal(err)
	}
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.scheduledDeployAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Link != "/apps/web/deploys" || items[0].Title != "Scheduled deploy of web was missed" {
		t.Fatalf("items = %+v, want one missed deploy", items)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_new", ServiceName: "web", Image: "nginx:2", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now(),
	}); err != nil {
		t.Fatal(err)
	}
	if got := rt.scheduledDeployAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a newer deploy = %+v", got)
	}
}
