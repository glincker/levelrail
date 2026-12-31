package api

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestRolloutState_IgnoresRefusedAttempts(t *testing.T) {
	rt, db, cookie := newGateRouter(t)
	id, err := store.NewDeployAttemptID()
	if err != nil {
		t.Fatal(err)
	}
	err = db.SaveDeployAttempt(context.Background(), store.DeployAttempt{
		ID: id, ServiceName: "web", Image: "nginx:2", Source: store.DeployAttemptSourceImage,
		Status: store.DeployAttemptStatusRefused, StartedAt: time.Now(),
	})
	if err != nil {
		t.Fatal(err)
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/rollout/state", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got rolloutStateResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.DeployID != "" || got.Image != "" {
		t.Fatalf("refused attempt leaked into rollout state: %+v", got)
	}
}

func TestRolloutState_SkipsMoreThanAPageOfRefused(t *testing.T) {
	rt, db, cookie := newGateRouter(t)
	counter := &countingAttempts{DB: db}
	rt.deployAttempts = counter
	base := time.Now().Add(-time.Hour)
	for i := 0; i <= deployAttemptWalkPage+5; i++ {
		a := store.DeployAttempt{
			ID: fmt.Sprintf("dep_%04d", i), ServiceName: "web", Image: "nginx:2", Source: store.DeployAttemptSourceImage,
			Status: store.DeployAttemptStatusRefused, StartedAt: base.Add(time.Duration(i) * time.Second),
		}
		if i == 0 {
			a.Status = store.DeployAttemptStatusSucceeded
		}
		if err := db.SaveDeployAttempt(context.Background(), a); err != nil {
			t.Fatal(err)
		}
	}
	rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/rollout/state", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var got rolloutStateResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.DeployID != "dep_0000" {
		t.Fatalf("deploy_id = %q, want dep_0000", got.DeployID)
	}
	if n := counter.full.Load(); n != 0 {
		t.Fatalf("read the whole history %d times", n)
	}
}
