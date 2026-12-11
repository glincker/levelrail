package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestAppRestartsServesOnlyPermittedApps(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	code := 137
	for _, app := range []string{"web", "api"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: app, Image: app + ":1", Port: 80}); err != nil {
			t.Fatal(err)
		}
		if err := db.AddRestartEvent(ctx, store.RestartEvent{ServiceName: app, Container: app + "-a", At: time.Now(), ExitCode: &code, OOMKilled: true}, 10); err != nil {
			t.Fatal(err)
		}
	}
	tok := seedMatrixToken(t, db, "scoped-tok", []string{AbilityRead})
	attachTestPolicy(t, db, "deny-api", "Deny", "*", "app:api", store.PrincipalTypeToken, "scoped-tok")

	get := func(path string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		bearer(tok)(req)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec
	}
	rec := get("/api/v1/apps/web/restarts")
	var out appRestartsResource
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("web = %d %s", rec.Code, rec.Body)
	}
	if len(out.Restarts) != 1 || !out.Restarts[0].OOMKilled || out.Restarts[0].ExitCode == nil || *out.Restarts[0].ExitCode != 137 {
		t.Fatalf("restarts = %+v", out.Restarts)
	}
	if rec := get("/api/v1/apps/api/restarts"); rec.Code != http.StatusForbidden {
		t.Fatalf("other project's app = %d %s, want 403", rec.Code, rec.Body)
	}
	if rec := get("/api/v1/apps/web/restarts?limit=x"); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad limit = %d", rec.Code)
	}
}
