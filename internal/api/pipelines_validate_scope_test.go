package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestValidatePipelineScope(t *testing.T) {
	rt, db, _ := newPipelineRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedScheduledTaskApp(t, db, "app-a")
	seedScheduledTaskApp(t, db, "app-b")
	tok := seedMatrixToken(t, db, "validate-scope", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-app-b", "Deny", "*", "app:app-b", store.PrincipalTypeToken, "validate-scope")

	yaml := "version: 1\nname: deploy\non:\n  pipeline: { pipelines: [build] }\njobs:\n  a:\n    image: alpine:3\n    steps:\n      - run: echo ok\n"
	post := func(mutate func(*http.Request), app string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/pipelines/validate", strings.NewReader(jsonBody(t, map[string]string{"yaml": yaml, "app": app})))
		mutate(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	admin := func(r *http.Request) { r.AddCookie(cookie) }

	// app-b owns a pipeline named build, so an authorized caller gets no warning for it.
	now := time.Now().UTC()
	if _, err := db.SavePipeline(context.Background(), store.Pipeline{ID: "pb", AppName: "app-b", Name: "build", YAML: apiPipelineYAML, Enabled: true, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	const warn = "no pipeline named"
	if rec := post(admin, "app-b"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), warn) {
		t.Fatalf("authorized caller: %d %s, want no warning", rec.Code, rec.Body.String())
	}
	// A denied app must look exactly like an unknown one, so the existing name is not revealed.
	denied := post(bearer(tok), "app-b")
	unknown := post(bearer(tok), "no-such-app")
	if denied.Code != http.StatusOK || !strings.Contains(denied.Body.String(), warn) {
		t.Fatalf("denied app revealed the pipeline: %d %s", denied.Code, denied.Body.String())
	}
	if denied.Code != unknown.Code || denied.Body.String() != unknown.Body.String() {
		t.Fatalf("denied %d %s differs from unknown %d %s", denied.Code, denied.Body.String(), unknown.Code, unknown.Body.String())
	}
}
