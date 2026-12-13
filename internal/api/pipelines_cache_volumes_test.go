package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
)

type fakeCacheVolumes struct{ dry []bool }

func (f *fakeCacheVolumes) CacheVolumes(context.Context) ([]pipeline.CacheVolume, error) {
	return []pipeline.CacheVolume{{Name: "t-plcache-a", SizeBytes: 7}}, nil
}

func (f *fakeCacheVolumes) PruneCacheVolumes(_ context.Context, dry bool) (pipeline.CacheVolumePrune, error) {
	f.dry = append(f.dry, dry)
	return pipeline.CacheVolumePrune{DryRun: dry}, nil
}

func TestPipelineCacheVolumesRoutes(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithPipelines(db, &holdRunner{}))
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/pipelines/cache-volumes"},
		{http.MethodPost, "/api/v1/pipelines/cache-volumes/prune"},
	})
	fake := &fakeCacheVolumes{}
	rt.SetPipelineCacheVolumes(fake)
	cookie := loginTestSession(t, rt, db)
	h := rt.Handler()
	call := func(method, path, body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authedRequest(t, cookie, method, path, body))
		return rec
	}
	var list pipelineCacheVolumesResponse
	rec := call(http.MethodGet, "/api/v1/pipelines/cache-volumes", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || rec.Code != http.StatusOK || list.TotalBytes != 7 {
		t.Fatalf("list = %d %s", rec.Code, rec.Body.String())
	}
	// No body and an empty object are dry runs; only an explicit false removes.
	call(http.MethodPost, "/api/v1/pipelines/cache-volumes/prune", "")
	call(http.MethodPost, "/api/v1/pipelines/cache-volumes/prune", "{}")
	call(http.MethodPost, "/api/v1/pipelines/cache-volumes/prune", `{"dry_run":false}`)
	if len(fake.dry) != 3 || !fake.dry[0] || !fake.dry[1] || fake.dry[2] {
		t.Fatalf("dry flags = %v", fake.dry)
	}
}
