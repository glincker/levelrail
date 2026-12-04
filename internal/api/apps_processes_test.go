package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppProcessesScaleAndRetry(t *testing.T) {
	ctx := context.Background()
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "shop:v1", Port: 3000}); err != nil {
		t.Fatalf("save: %v", err)
	}
	procs := map[string]spec.Process{"worker": {Command: []string{"work"}}, "release": {Command: []string{"migrate"}}}
	if err := db.SaveServiceProcesses(ctx, "shop", "shop:v1", procs); err != nil {
		t.Fatalf("save processes: %v", err)
	}
	call := func(method, path, body string, want int) {
		t.Helper()
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.AddCookie(cookie)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		if rec.Code != want {
			t.Fatalf("%s %s = %d %s, want %d", method, path, rec.Code, rec.Body.String(), want)
		}
	}
	call(http.MethodPut, "/api/v1/apps/shop/processes/worker", `{"replicas":4}`, http.StatusOK)
	call(http.MethodPut, "/api/v1/apps/shop/processes/release", `{"replicas":1}`, http.StatusNotFound)
	call(http.MethodPost, "/api/v1/apps/shop/processes/release/retry", "", http.StatusConflict)
	call(http.MethodGet, "/api/v1/apps/shop/processes", "", http.StatusOK)
	got, err := db.GetServiceProcesses(ctx, "shop")
	if err != nil || got["worker"].Replicas == nil || *got["worker"].Replicas != 4 {
		t.Fatalf("processes = %+v, %v", got, err)
	}
}
