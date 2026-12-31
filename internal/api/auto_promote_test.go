package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

type brokenAutoPromoteStore struct{ *store.DB }

func (brokenAutoPromoteStore) AutoPromoteReleaseSeen(context.Context, string, string, int) (bool, error) {
	return false, errors.New("disk")
}

func TestAutoPromoteSweep(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	seedPromotionFixture(t, db)
	for _, e := range []store.Environment{
		{ID: "env_ap_dev", ProjectID: "proj_1", Name: "dev", Kind: store.EnvironmentKindDev, SortOrder: 10, CreatedAt: "2026-08-20T00:00:00Z"},
		{ID: "env_ap_stg", ProjectID: "proj_1", Name: "staging", Kind: store.EnvironmentKindUAT, SortOrder: 20, CreatedAt: "2026-08-20T00:00:00Z"},
	} {
		if err := db.SaveEnvironment(ctx, e); err != nil {
			t.Fatalf("env: %v", err)
		}
	}
	order, protected := 30, true
	if err := db.UpdateEnvironment(ctx, "env_prod", store.EnvironmentPatch{SortOrder: &order, Protected: &protected}); err != nil {
		t.Fatalf("protect: %v", err)
	}
	if err := db.SetServiceEnvironment(ctx, "web-staging", "env_ap_stg"); err != nil {
		t.Fatalf("tag: %v", err)
	}
	if err := db.UpsertConditions(ctx, applicationControllerName("web-staging"), []reconcile.Condition{{Type: "Ready", Status: reconcile.ConditionTrue}}); err != nil {
		t.Fatalf("conditions: %v", err)
	}
	pinned, err := db.GetDesiredService(ctx, "web-staging")
	if err != nil {
		t.Fatalf("source: %v", err)
	}
	pinned.Image = "levelrail/web:2@sha256:" + strings.Repeat("a", 64)
	if err := db.SaveDesiredService(ctx, *pinned); err != nil {
		t.Fatalf("pin: %v", err)
	}
	deployer := storeUserWithAbilitiesForTest(t, db, "deployer@example.com", []string{AbilityRoot})
	if err := db.SaveAuditEntry(ctx, store.AuditEntry{
		ID: "aud_deployer", ActorType: store.PrincipalTypeUser, ActorID: deployer.ID, ActorName: "deployer",
		Ability: AbilityDeploy, Method: http.MethodPost, Path: "/api/v1/apps/web-staging/deploys",
		StatusCode: http.StatusAccepted, CreatedAt: store.FormatAuditTime(time.Now()),
	}); err != nil {
		t.Fatalf("audit: %v", err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web-staging/auto-promote", `{"enabled":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("enable = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := rt.runtimeSettings.Set(ctx, "environments.auto_promote_min_soak", json.RawMessage(`"0s"`), "test"); err != nil {
		t.Fatalf("soak: %v", err)
	}

	pending := func() int {
		a, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web-prod")
		if err != nil {
			t.Fatalf("approvals: %v", err)
		}
		return len(a)
	}
	rt.apps = brokenAutoPromoteStore{db}
	rt.sweepAutoPromote(ctx)
	if n := pending(); n != 0 {
		t.Fatalf("store error still filed %d approvals", n)
	}
	rt.apps = db
	rt.sweepAutoPromote(ctx)
	rt.sweepAutoPromote(ctx)
	if n := pending(); n != 1 {
		t.Fatalf("approvals = %d, want exactly 1", n)
	}
	target, err := db.GetDesiredService(ctx, "web-prod")
	if err != nil || target.Image != "levelrail/web:1" {
		t.Fatalf("protected target was deployed: %+v, %v", target, err)
	}
	held, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web-prod")
	if err != nil {
		t.Fatalf("approvals: %v", err)
	}
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, deployer.ID), http.MethodPost, "/api/v1/deploy-approvals/"+held[0].ID+"/approve", `{}`))
	if rec.Code != http.StatusForbidden {
		t.Fatalf("the source deployer approved: %d %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetAppAutoPromote(ctx, "web-staging")
	if err != nil || got.LastResult != autoPromoteResultPending {
		t.Fatalf("result = %+v, %v", got, err)
	}
}

// After a move to another target, the last result still belongs to the old one.
func TestAutoPromoteHidesLastResultOfUnreadableOldTarget(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for _, app := range []string{"src", "old", "new"} {
		seedApp(t, db, app)
	}
	last := store.AppAutoPromote{AppName: "src", TargetApp: "old", LastTarget: "old", LastResult: autoPromoteResultFailed, LastDetail: "gate refused"}
	if err := db.SaveAppAutoPromote(ctx, last); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppAutoPromoteResult(ctx, last); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveAppAutoPromote(ctx, store.AppAutoPromote{AppName: "src", TargetApp: "new"}); err != nil {
		t.Fatal(err)
	}
	read := func(hide string) autoPromoteLast {
		t.Helper()
		user := storeUserWithAbilitiesForTest(t, db, "no-"+hide+"@example.com", []string{AbilityRead})
		attachTestPolicy(t, db, "hide-"+hide, "Deny", AbilityRead, "app:"+hide, store.PrincipalTypeUser, user.ID)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, sessionCookieForTest(t, rt, user.ID), http.MethodGet, "/api/v1/apps/src/auto-promote", ""))
		var out autoPromoteResource
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK || out.Last == nil {
			t.Fatalf("read = %d %s", rec.Code, rec.Body)
		}
		return *out.Last
	}
	if got := read("old"); got.TargetApp != "" || got.Detail != "" || got.Result != autoPromoteResultFailed {
		t.Errorf("without read on the old target: %+v", got)
	}
	if got := read("new"); got.TargetApp != "old" || got.Detail != "gate refused" {
		t.Errorf("without read on the new target: %+v", got)
	}
}
