package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestArtifactRetentionRoutes(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	rt.SetArtifactRetention(db)
	cookie := loginTestSession(t, rt, db)
	p := store.Project{ID: "p1", Name: "web", CreatedAt: time.Now().UTC().Format(time.RFC3339)}
	if err := db.SaveProject(t.Context(), p); err != nil {
		t.Fatal(err)
	}
	url := "/api/v1/projects/" + p.ID + "/artifact-retention"
	do := func(method, body string) (int, artifactRetentionResource) {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, method, url, body))
		var out artifactRetentionResource
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	if code, out := do(http.MethodGet, ""); code != http.StatusOK || out.Own || out.KeepRuns != 0 {
		t.Fatalf("default = %d %+v", code, out)
	}
	if code, out := do(http.MethodPut, `{"keep_runs":5,"keep_days":14}`); code != http.StatusOK || !out.Own || out.KeepRuns != 5 || out.KeepDays != 14 {
		t.Fatalf("put = %d %+v", code, out)
	}
	if code, _ := do(http.MethodPut, `{"keep_runs":-1}`); code != http.StatusBadRequest {
		t.Fatalf("negative accepted, code %d", code)
	}
	if code, _ := do(http.MethodDelete, ""); code != http.StatusNoContent {
		t.Fatalf("delete = %d", code)
	}
	if _, out := do(http.MethodGet, ""); out.Own {
		t.Fatal("limits survived delete")
	}
}
