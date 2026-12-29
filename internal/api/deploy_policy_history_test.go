package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeployPolicyDryRunHistory(t *testing.T) {
	rt, db, cookie := newSafetyRouter(t, stubResolver{})
	ctx := context.Background()
	seed := func(id, image, status string, age time.Duration) {
		t.Helper()
		at := time.Now().Add(-age)
		if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: "web", Image: image,
			Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: at}); err != nil {
			t.Fatal(err)
		}
		if err := db.FinishDeployAttempt(ctx, id, status, at, ""); err != nil {
			t.Fatal(err)
		}
	}
	seed("a", "nginx:latest", store.DeployAttemptStatusSucceeded, time.Hour)
	seed("b", "nginx:1.27", store.DeployAttemptStatusSucceeded, time.Hour)
	seed("c", "nginx:latest", store.DeployAttemptStatusFailed, time.Hour)
	seed("d", "nginx:latest", store.DeployAttemptStatusSucceeded, 40*24*time.Hour)

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-policies/check",
		`{"scope":"org","scope_id":"org","history_days":30,"rules":{"forbid_latest_tag":{"mode":"enforce"}}}`))
	var res policyCheckResult
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("check = %d %s", rec.Code, rec.Body)
	}
	h := res.History
	if h == nil || h.Days != 30 || h.Deploys != 2 || h.Flagged != 1 || len(h.Apps) != 1 || h.Apps[0].App != "web" {
		t.Fatalf("history = %+v", h)
	}

	none := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/deploy-policies/check",
		`{"scope":"org","scope_id":"org","history_days":30,"rules":{"max_replicas":{"mode":"enforce","limit":1}}}`))
	res = policyCheckResult{}
	if err := json.Unmarshal(none.Body.Bytes(), &res); err != nil || res.History != nil {
		t.Fatalf("a rule that past deploys cannot be judged by reported history: %s", none.Body)
	}
}
