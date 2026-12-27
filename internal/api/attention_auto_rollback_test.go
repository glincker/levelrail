package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAutoRollbackAttention_ClearsOnNextDeploy(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "web:1"}); err != nil {
		t.Fatal(err)
	}
	start := time.Now().Add(-time.Hour)
	save := func(id, image, source string, at time.Duration) {
		t.Helper()
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
			ID: id, ServiceName: "web", Image: image, Source: source,
			Status: store.DeployAttemptStatusSucceeded, StartedAt: start.Add(at),
		}); err != nil {
			t.Fatal(err)
		}
	}
	save("dep_1", "web:1", store.DeployAttemptSourceImage, 0)
	save("dep_2", "web:2", store.DeployAttemptSourceImage, time.Minute)
	save("dep_3", "web:1", store.DeployAttemptSourceAutoRollback, 2*time.Minute)
	save("dep_4", "web:1", store.DeployAttemptSourceRestart, 3*time.Minute)
	r := authedRequest(t, loginTestSession(t, rt, db), "GET", "/api/v1/attention/feed", "")
	items := rt.autoRollbackAttentionItems(r, []string{AbilityRead})
	if len(items) != 1 || items[0].Title != "web was rolled back automatically from web:2 to web:1" || items[0].Link != "/apps/web/deploys/dep_2/logs" {
		t.Fatalf("items = %+v", items)
	}
	save("dep_5", "web:3", store.DeployAttemptSourceImage, 4*time.Minute)
	if got := rt.autoRollbackAttentionItems(r, []string{AbilityRead}); len(got) != 0 {
		t.Fatalf("after a newer deploy = %+v", got)
	}
}
