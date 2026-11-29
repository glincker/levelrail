package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestDeployStagesNameTheSelectedBuildDriver(t *testing.T) {
	rt, db := newDeployTraceRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	if _, err := rt.runtimeSettings.Set(context.Background(), KeyBuildDriver, json.RawMessage(`"buildah"`), "test"); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	seedTracedAttempt(t, db, "dep_bh",
		store.DeployTraceStep{Step: "build_stage", Key: "build_stage.build", Status: "done", Detail: "vertices=1 cached=1 bytes=1\nx", StartedAt: now, EndedAt: now.Add(time.Second), DurationMS: 1000},
	)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/dep_bh/stages", ""))
	var body struct {
		Driver string `json:"driver"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Driver != "buildah" {
		t.Fatalf("driver = %q, body %s", body.Driver, rec.Body.String())
	}
}

func TestDeployStagesResponseNamesDriverAndKeepsFields(t *testing.T) {
	rt, db := newDeployTraceRouter(t)
	cookie := loginTestSession(t, rt, db)
	now := time.Now().UTC()
	seedTracedAttempt(t, db, "dep_stg",
		store.DeployTraceStep{Step: "build_stage", Key: "build_stage.build", Status: "done", Detail: "vertices=2 cached=2 bytes=10\nline", StartedAt: now, EndedAt: now.Add(time.Second), DurationMS: 1000},
	)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/deploys/dep_stg/stages", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"deploy_id", "status", "stages", "wall_ms", "stages_ms", "driver", "capabilities"} {
		if _, ok := raw[k]; !ok {
			t.Errorf("response missing %q: %s", k, rec.Body.String())
		}
	}
	var body struct {
		Driver       string `json:"driver"`
		Capabilities struct {
			StageEvents   bool `json:"stage_events"`
			PerStageCache bool `json:"per_stage_cache"`
		} `json:"capabilities"`
		Stages []struct {
			Cache      string `json:"cache"`
			CacheState string `json:"cache_state"`
		} `json:"stages"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Driver != "buildkit" || !body.Capabilities.StageEvents || !body.Capabilities.PerStageCache {
		t.Errorf("driver = %q caps = %+v", body.Driver, body.Capabilities)
	}
	if len(body.Stages) != 1 || body.Stages[0].Cache != "hit" || body.Stages[0].CacheState != "hit" {
		t.Errorf("stages = %+v", body.Stages)
	}
}
