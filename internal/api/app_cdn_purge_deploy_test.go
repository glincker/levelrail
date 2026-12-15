package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/cdn"
)

func optInPurge(t *testing.T, rt *Router, on bool) {
	t.Helper()
	if err := rt.appCDNPurgeStore().SetAppPurgeOnDeploy(context.Background(), "web", on, "t"); err != nil {
		t.Fatal(err)
	}
	cdn.DefaultCoalescer().Forget("web")
}

func TestDeployPurge_OnByDefaultCoalescedAndOptOut(t *testing.T) {
	f := &cdnFake{}
	rt, _ := newCDNFixture(t, f, true)
	ctx := context.Background()
	cdn.DefaultCoalescer().Forget("web")
	for range 3 {
		if w := rt.deployPurgeWarning(ctx, "web", cdn.TriggerDeploy); w != "" {
			t.Fatal(w)
		}
	}
	if len(f.purged) != 1 {
		t.Fatalf("3 deploys inside the window purged %d times, want 1", len(f.purged))
	}
	if rt.deployPurgeWarning(ctx, "web", cdn.TriggerRollback); len(f.purged) != 2 {
		t.Fatalf("rollback must purge regardless of the window: %d", len(f.purged))
	}
	optInPurge(t, rt, false)
	if rt.deployPurgeWarning(ctx, "web", cdn.TriggerDeploy); len(f.purged) != 2 {
		t.Fatalf("opted-out app purged on deploy: %d", len(f.purged))
	}
}

func TestDeployPurge_FailureIsAWarningAndRecorded(t *testing.T) {
	f := &cdnFake{failing: true}
	rt, _ := newCDNFixture(t, f, true)
	cdn.DefaultCoalescer().Forget("web")
	w := rt.deployPurgeWarning(context.Background(), "web", cdn.TriggerDeploy)
	if w == "" {
		t.Fatal("expected a warning for a failed purge")
	}
	rows := rt.cdnPurgeHistory(context.Background()).List("web", 1)
	if len(rows) != 1 || rows[0].OK || rows[0].Trigger != cdn.TriggerDeploy || rows[0].Error == "" {
		t.Fatalf("history = %+v", rows)
	}
}

func TestHandlePurgeAppCDN_Manual(t *testing.T) {
	f := &cdnFake{}
	rt, _ := newCDNFixture(t, f, true)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/apps/web/cdn/purge", nil)
	req.SetPathValue("name", "web")
	rec := httptest.NewRecorder()
	rt.handlePurgeAppCDN(rec, req)
	if rec.Code != http.StatusAccepted || len(f.purged) != 1 {
		t.Fatalf("code=%d purged=%v body=%s", rec.Code, f.purged, rec.Body.String())
	}
}
