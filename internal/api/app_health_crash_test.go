package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/deploysafety"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

type defaultCrashRule struct{ AlertRules }

func (defaultCrashRule) ListRulesForResource(_ context.Context, resource string) ([]alerting.Rule, error) {
	if resource != alerting.DefaultRuleResource {
		return nil, nil
	}
	return []alerting.Rule{{ID: alerting.DefaultCrashloopRuleID, Kind: alerting.KindCrashloop, ResourceID: resource, RestartCountThreshold: 3, RestartWindow: 10 * time.Minute}}, nil
}

func TestHandleGetAppHealthExplain_AgreesWithPlatformCrashloopAlert(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "api", Image: "img:v1", Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	tracker := alerting.NewRestartTracker()
	for range 5 {
		tracker.Observe("service:api", "api-0123abcd", time.Now())
	}
	rt.alertRules = defaultCrashRule{}
	rt.SetRestartCounter(tracker)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/api/health-explain", ""))
	var got appHealthExplainResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Crashloop || got.Restarts == nil || *got.Restarts != 4 || got.State != healthExplainFailing {
		t.Fatalf("got = %+v body=%s", got, rec.Body.String())
	}
}

func TestCrashViewResetsAfterHealthyRestart(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	now := time.Now()
	tracker := alerting.NewRestartTracker()
	for i := range 5 {
		tracker.Observe("service:api", "api-0123abcd", now.Add(-time.Duration(i+3)*time.Minute))
	}
	rt.alertRules = defaultCrashRule{}
	rt.SetRestartCounter(tracker)
	if _, _, looping := rt.crashView(ctx, "api", now); !looping {
		t.Fatal("want a crash loop before the restart")
	}
	done := now.Add(-time.Minute)
	a := store.DeployAttempt{ID: "dep1", ServiceName: "api", Image: "img:v1", Source: store.DeployAttemptSourceRestart, Status: store.DeployAttemptStatusSucceeded, StartedAt: done.Add(-time.Second)}
	if err := db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, done, ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployAttemptRollout(ctx, a.ID, store.RolloutStateServing); err != nil {
		t.Fatal(err)
	}
	if n, _, looping := rt.crashView(ctx, "api", now); looping || n != 0 {
		t.Fatalf("after a healthy restart: restarts = %d, looping = %v", n, looping)
	}
}

func TestCrashViewResetsWhenRollbackReleaseBecomesHealthy(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	now := time.Now()
	svc := store.DesiredService{Name: "api", Image: "img:v1", Replicas: 1}
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	a := store.DeployAttempt{ID: "dep1", ServiceName: "api", Image: "img:v1", Source: store.DeployAttemptSourceAutoRollback, Status: store.DeployAttemptStatusSucceeded, StartedAt: now.Add(-6 * time.Minute)}
	if err := db.SaveDeployAttempt(ctx, a); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, now.Add(-5*time.Minute), ""); err != nil {
		t.Fatal(err)
	}
	if err := db.SetDeployAttemptRollout(ctx, a.ID, store.RolloutStateServing); err != nil {
		t.Fatal(err)
	}
	if err := db.RecordGateEvent(ctx, store.DeployGateEvent{DeployAttemptID: a.ID, ServiceName: "api", Phase: deploysafety.PhaseCutover, Status: deploysafety.StatusPassed, At: now.Add(-2 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	tracker := alerting.NewRestartTracker()
	// Restarts of the failed release, before and after the restored one went healthy.
	for _, ago := range []time.Duration{4 * time.Minute, 3 * time.Minute, time.Minute} {
		tracker.Observe("service:api", "api-failed", now.Add(-ago))
	}
	rt.alertRules = defaultCrashRule{}
	rt.deployGate = db
	rt.SetRestartCounter(tracker)
	if n, _, looping := rt.crashView(ctx, "api", now); looping || n != 0 {
		t.Fatalf("restarts = %d, looping = %v, want a clean window", n, looping)
	}
	current := application.ReplicaContainerName("api", application.NameImage(svc), svc.RestartNonce, 0)
	tracker.Observe("service:api", current, now.Add(-90*time.Second))
	tracker.Observe("service:api", current, now.Add(-30*time.Second))
	if n, _, _ := rt.crashView(ctx, "api", now); n != 1 {
		t.Fatalf("restarts = %d, want the restored release's own restart", n)
	}
}

func TestMissingIconLineIsNotAnAppError(t *testing.T) {
	t.Parallel()
	for line, want := range map[string]bool{
		`[error] open() "/usr/share/nginx/html/favicon.ico" failed (2: No such file or directory)`: true,
		`GET /favicon.ico 404`:         true,
		`database connection refused`:  false,
		`favicon.ico handler panicked`: false,
	} {
		if got := missingIconLine.MatchString(line); got != want {
			t.Errorf("%q = %v, want %v", line, got, want)
		}
	}
}
