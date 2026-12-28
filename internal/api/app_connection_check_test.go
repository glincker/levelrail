package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppConnectionCheck_TakesAndReleasesProbeSlot(t *testing.T) {
	rt, db, fake, _, _ := newExternalTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	fake.execOut = hostedProbeOK
	rec := viewerDo(t, rt, cookie, http.MethodPost, "/api/v1/external-databases", hostedURL())
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "web", Image: "nginx:1", Port: 80,
		DatabaseEnv: map[string]store.DatabaseEnvRef{"DATABASE_URL": {Database: "neon-main", Field: "url"}},
	}); err != nil {
		t.Fatal(err)
	}
	const path = "/api/v1/apps/web/connections/DATABASE_URL/test"

	req := authedRequest(t, cookie, http.MethodPost, path, "")
	var releases []func()
	for {
		rel, ok := rt.acquireExternalProbe(req)
		if !ok {
			break
		}
		releases = append(releases, rel)
	}
	rec = viewerDo(t, rt, cookie, http.MethodPost, path, "")
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("over the limit = %d, want 429 %s", rec.Code, rec.Body.String())
	}
	for _, rel := range releases {
		rel()
	}
	for i := 0; i <= len(releases); i++ {
		rec = viewerDo(t, rt, cookie, http.MethodPost, path, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("call %d after release = %d %s", i, rec.Code, rec.Body.String())
		}
	}
}
