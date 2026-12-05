package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeliveryMetrics_ScopedCaller(t *testing.T) {
	f := newTeamFixture(t)
	db, ok := f.rt.deployAttempts.(*store.DB)
	if !ok {
		t.Fatal("expected a real store")
	}
	now := time.Now().UTC()
	for i, app := range []string{appA, appB, appB} {
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: id, ServiceName: app, Image: "x:1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: now.Add(-time.Duration(i+1) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(context.Background(), id, store.DeployAttemptStatusSucceeded, now, ""); err != nil {
			t.Fatal(err)
		}
	}
	owner := withCookie(f.cookies[store.TeamRoleOwner])
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/delivery-metrics?window=7d", "", owner)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var got deliveryMetricsResponse
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Deployments != 1 || len(got.Apps) != 1 || got.Apps[0].App != appA {
		t.Errorf("another team's deploys leaked: %s", body)
	}
	if got.ChangeFailureRate.Value != nil || got.LeadTime.Value != nil {
		t.Errorf("thin data must be unknown: %s", body)
	}
	if code, body = teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appB+"/delivery-metrics", "", owner); code == http.StatusOK {
		t.Errorf("another team's app readable: %s", body)
	}
	if code, _ = teamDo(t, f.rt, http.MethodGet, "/api/v1/delivery-metrics?window=2h", "", owner); code != http.StatusBadRequest {
		t.Errorf("short window status = %d", code)
	}
}
