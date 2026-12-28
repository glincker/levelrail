package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDeployBudgetRoutes(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "img:1", Port: 80}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	const path = "/api/v1/apps/web/deploy-budget"
	for _, tc := range []struct {
		method, path, body string
		status             int
		want               string
	}{
		{http.MethodGet, path, "", http.StatusOK, `"budget_seconds":0`},
		{http.MethodPut, path, `{"budget_seconds":90}`, http.StatusOK, `"budget_seconds":90`},
		{http.MethodGet, path, "", http.StatusOK, `"budget_seconds":90`},
		{http.MethodPut, path, `{"budget_seconds":-1}`, http.StatusBadRequest, "budget_seconds"},
		{http.MethodPut, path, `{}`, http.StatusBadRequest, "budget_seconds"},
		{http.MethodGet, "/api/v1/apps/nope/deploy-budget", "", http.StatusNotFound, "not found"},
	} {
		rec := doJSON(t, rt, tc.method, tc.path, tc.body, cookie)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.want) {
			t.Fatalf("%s %s %s = %d %s, want %d with %s", tc.method, tc.path, tc.body, rec.Code, rec.Body.String(), tc.status, tc.want)
		}
	}
}
