package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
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
