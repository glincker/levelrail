package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeliveryFailures_ScopedAndOther(t *testing.T) {
	f := newTeamFixture(t)
	db, ok := f.rt.deployAttempts.(*store.DB)
	if !ok {
		t.Fatal("expected a real store")
	}
	now := time.Now().UTC()
	for i, app := range []string{appA, appB} {
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		if err := db.SaveDeployAttempt(context.Background(), store.DeployAttempt{ID: id, ServiceName: app, Image: "x:1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: now.Add(-time.Duration(i+1) * time.Hour)}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(context.Background(), id, store.DeployAttemptStatusFailed, now, "something nobody has seen before"); err != nil {
			t.Fatal(err)
		}
	}
	owner := withCookie(f.cookies[store.TeamRoleOwner])
	code, body := teamDo(t, f.rt, http.MethodGet, "/api/v1/delivery-failures?window=7d", "", owner)
	if code != http.StatusOK {
		t.Fatalf("status %d: %s", code, body)
	}
	var got deliveryFailuresResponse
	if err := json.Unmarshal([]byte(body), &got); err != nil {
		t.Fatal(err)
	}
	if got.Total != 1 || len(got.Reasons) != 1 || got.Reasons[0].Code != otherFailureCode || len(got.Reasons[0].Apps) != 1 || got.Reasons[0].Apps[0] != appA {
		t.Errorf("unexpected reasons: %s", body)
	}
	if code, body = teamDo(t, f.rt, http.MethodGet, "/api/v1/apps/"+appB+"/delivery-failures", "", owner); code == http.StatusOK {
		t.Errorf("another team's app readable: %s", body)
	}
}
