package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// projectRouteStatements runs one warm request per path as a team member and
// returns the statements each one ran, measured by the store's timing driver.
func projectRouteStatements(t *testing.T, paths []string) map[string]int64 {
	t.Helper()
	f := newTeamFixture(t)
	// The real project wiring on a bare mux: the timing middleware would
	// replace the counter this test reads, and only reports to root callers.
	h := http.NewServeMux()
	f.rt.registerProjectRoutes(h)
	store.SetStatementTiming(store.StatementTimingConfig{Enabled: true})
	t.Cleanup(func() { store.SetStatementTiming(store.StatementTimingConfig{Enabled: false}) })
	cookie := f.cookies[store.TeamRoleDeveloper]
	out := map[string]int64{}
	for _, p := range paths {
		var n int64
		// The first call warms process caches, so the second is the steady cost.
		for range 2 {
			ctx, stats := store.WithStatementStats(context.Background())
			req := httptest.NewRequest(http.MethodGet, p, nil).WithContext(ctx)
			req.AddCookie(cookie)
			rec := httptest.NewRecorder()
			authMemoMiddleware(h).ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("GET %s = %d %s", p, rec.Code, rec.Body.String())
			}
			n, _ = stats.Snapshot()
		}
		out[p] = n
	}
	return out
}

// Project scoped reads resolve the caller's project access once per request.
func TestProjectAccessReadsPerRequest(t *testing.T) {
	// Measured ceilings: 22, 38 and 20 statements before the access gate
	// shared its answer with the handlers.
	budget := map[string]int64{
		"/api/v1/projects/" + projA:                   13,
		"/api/v1/projects/" + projA + "/apps":         35,
		"/api/v1/projects/" + projA + "/canvas-draft": 13,
	}
	paths := make([]string, 0, len(budget))
	for p := range budget {
		paths = append(paths, p)
	}
	got := projectRouteStatements(t, paths)
	for _, p := range paths {
		if got[p] > budget[p] {
			t.Errorf("GET %s ran %d statements, want at most %d", p, got[p], budget[p])
		}
	}
}

// Steps of a long project run never reuse the gate's frozen caller.
func TestProjectAccessStepsResolveCallerFresh(t *testing.T) {
	memo := &projectAccessMemo{allowed: map[string]bool{}}
	ctx := context.WithValue(context.Background(), projectAccessCtxKey{}, memo)
	ex := &projectExecutor{r: httptest.NewRequest(http.MethodPost, "/api/v1/projects/p/deploy", nil)}
	var seen *projectAccessMemo
	if _, err := ex.sub(ctx, http.MethodGet, "/x", nil, "", func(w http.ResponseWriter, r *http.Request) {
		seen = projectAccessFrom(r.Context())
		w.WriteHeader(http.StatusOK)
	}); err != nil {
		t.Fatal(err)
	}
	if seen != nil {
		t.Fatal("step context still carries the access memo")
	}
}
