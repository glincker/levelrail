package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/store"
)

func newStepCacheRouter(t *testing.T) (*Router, *store.DB, *pipeline.DiskStepCache) {
	t.Helper()
	db := openTestDB(t)
	c, err := pipeline.NewDiskStepCache(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	rt := NewRouter(discardLogger(), testBrand(), db, WithPipelines(db, &holdRunner{}))
	rt.SetPipelineStepCache(c)
	return rt, db, c
}

func TestPipelineStepCacheRoutes_RequireAuth(t *testing.T) {
	rt, _, _ := newStepCacheRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/apps/web/pipeline-cache"},
		{http.MethodDelete, "/api/v1/apps/web/pipeline-cache"},
	})
}

func TestPipelineStepCacheShowAndClearStaysInApp(t *testing.T) {
	rt, db, c := newStepCacheRouter(t)
	for _, app := range []string{"web", "api"} {
		if _, err := c.Save(app, "deps", "k1", 0, func(w io.Writer) error { _, err := w.Write([]byte("12345")); return err }); err != nil {
			t.Fatal(err)
		}
	}
	cookie := loginTestSession(t, rt, db)
	h := rt.Handler()
	do := func(method string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, authedRequest(t, cookie, method, "/api/v1/apps/web/pipeline-cache", ""))
		return rec
	}
	var got pipelineStepCacheResponse
	rec := do(http.MethodGet)
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK || len(got.Entries) != 1 || got.TotalBytes != 5 {
		t.Fatalf("show: %d %s", rec.Code, rec.Body.String())
	}
	var cleared pipelineStepCacheClearResponse
	rec = do(http.MethodDelete)
	if err := json.Unmarshal(rec.Body.Bytes(), &cleared); err != nil || cleared.Removed != 1 {
		t.Fatalf("clear: %d %s", rec.Code, rec.Body.String())
	}
	if es, _ := c.List("api"); len(es) != 1 {
		t.Fatal("clearing one app removed another app's entries")
	}
}
