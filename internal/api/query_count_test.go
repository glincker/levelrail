package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	// The home bundle replays about 30 reads, each paying the auth preamble, so it varies by a couple of statements run to run.
	queryCountBundleSlack = 5
	queryCountSmallApps   = 10
	queryCountLargeApps   = 30
	queryCountAttempts    = 100
	// The advisor refresh is polled for up to ticks x tick (15s).
	queryCountAdvisorWaitTicks = 300
	queryCountAdvisorTick      = 50 * time.Millisecond
)

// hotReadRoutes are the dashboard read paths whose SQL statement count must not grow with app count.
var hotReadRoutes = []string{
	"/api/v1/home/bundle",
	"/api/v1/attention/feed",
	"/api/v1/apps",
	"/api/v1/apps/app-0",
	"/api/v1/apps/app-0/status",
	"/api/v1/deployments",
	"/api/v1/nodes",
	"/api/v1/topology",
	"/api/v1/apps/app-0/alerts",
	"/api/v1/domains",
	"/api/v1/projects",
	"/api/v1/deployments/timeline",
}

// queryCountCeiling is the measured statement count per route plus 20 percent headroom.
var queryCountCeiling = map[string]int64{
	"/api/v1/home/bundle":          299,
	"/api/v1/attention/feed":       60,
	"/api/v1/apps":                 23,
	"/api/v1/apps/app-0":           22,
	"/api/v1/apps/app-0/status":    14,
	"/api/v1/deployments":          14,
	"/api/v1/nodes":                15,
	"/api/v1/topology":             42,
	"/api/v1/apps/app-0/alerts":    11,
	"/api/v1/domains":              48,
	"/api/v1/projects":             18,
	"/api/v1/deployments/timeline": 11,
}

func seedQueryCountFixture(t *testing.T, db *store.DB, apps int) {
	t.Helper()
	ctx := context.Background()
	for i := range apps {
		svc := store.DesiredService{Name: fmt.Sprintf("app-%d", i), Image: "img:v1", Port: 3000, Domains: []string{fmt.Sprintf("app-%d.example.test", i)}}
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatalf("seed app: %v", err)
		}
	}
	for i := range 3 {
		n := store.Node{ID: fmt.Sprintf("node-%d", i), Name: fmt.Sprintf("node-%d", i), Address: fmt.Sprintf("10.0.0.%d:7000", i+1), Status: store.NodeStatusOnline, Schedulable: true, AcceptsAppWorkloads: true}
		if err := db.SaveNode(ctx, n); err != nil {
			t.Fatalf("seed node: %v", err)
		}
	}
	for i := range queryCountAttempts {
		svc := fmt.Sprintf("app-%d", i%apps)
		a := store.DeployAttempt{
			ID: fmt.Sprintf("dep-%d", i), ServiceName: svc, Image: "img:v1", Source: "image",
			Status: store.DeployAttemptStatusSucceeded, StartedAt: time.Now().Add(-time.Duration(i) * time.Minute), Sequence: int64(i + 1),
		}
		if err := db.SaveDeployAttempt(ctx, a); err != nil {
			t.Fatalf("seed attempt: %v", err)
		}
		if err := db.FinishDeployAttempt(ctx, a.ID, store.DeployAttemptStatusSucceeded, time.Now(), ""); err != nil {
			t.Fatalf("finish attempt: %v", err)
		}
	}
}

// waitAdvisorRefresh lets the advisor's background refresh, started by a stale cache, finish
// so its own statements are not counted against the route (slow runs such as -race hit this).
func waitAdvisorRefresh() {
	for range queryCountAdvisorWaitTicks {
		if !advisorRefreshing.Load() {
			return
		}
		time.Sleep(queryCountAdvisorTick)
	}
}

// measureQueryCounts returns store statements issued per request, after one warm-up call.
func measureQueryCounts(t *testing.T, apps int) map[string]int64 {
	t.Helper()
	rt, db, _ := newTestRouterWithAlerting(t)
	cookie := loginTestSession(t, rt, db)
	seedQueryCountFixture(t, db, apps)
	out := map[string]int64{}
	for _, route := range hotReadRoutes {
		get := func() *httptest.ResponseRecorder {
			rec := httptest.NewRecorder()
			rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, route, ""))
			return rec
		}
		get()
		waitAdvisorRefresh()
		before := db.Metrics().Queries
		rec := get()
		out[route] = db.Metrics().Queries - before
		if rec.Code >= http.StatusInternalServerError {
			t.Fatalf("GET %s status = %d body = %s", route, rec.Code, rec.Body.String())
		}
	}
	return out
}

func TestQueryCount_HotReadRoutesAreFlat(t *testing.T) {
	small := measureQueryCounts(t, queryCountSmallApps)
	large := measureQueryCounts(t, queryCountLargeApps)
	for _, route := range hotReadRoutes {
		t.Logf("%s small=%d large=%d", route, small[route], large[route])
		slack := int64(0)
		if route == "/api/v1/home/bundle" {
			slack = queryCountBundleSlack
		}
		if large[route] > small[route]+slack {
			t.Errorf("GET %s grows with app count: %d queries at %d apps, %d at %d", route, small[route], queryCountSmallApps, large[route], queryCountLargeApps)
		}
		if limit, ok := queryCountCeiling[route]; ok && large[route] > limit {
			t.Errorf("GET %s issued %d queries, ceiling %d", route, large[route], limit)
		}
	}
}
