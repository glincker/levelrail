package api

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/preview"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const (
	perfApps = 50
	// perfDockerDelay stands in for one Docker round trip on a throttled host.
	perfDockerDelay = 60 * time.Millisecond
	// perfMaxStatements bounds one list or summary request, whatever the app count.
	perfMaxStatements = 40
	perfMaxLatency    = 600 * time.Millisecond
)

type countingInspector struct {
	*fakeExecAppRuntime
	calls atomic.Int64
}

func (c *countingInspector) InspectContainerDetails(ctx context.Context, q docker.DetailQuery) ([]docker.ContainerDetail, error) {
	c.calls.Add(1)
	select {
	case <-time.After(perfDockerDelay):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	app := q.NamePrefix[:len(q.NamePrefix)-1]
	return []docker.ContainerDetail{{
		ID: app, Name: application.ReplicaContainerName(app, "img:v1", "", 0), InstanceID: q.LabelValue, RestartCount: 1,
	}}, nil
}

func perfFixture(t *testing.T) (*Router, *store.DB, *countingInspector, *http.Cookie) {
	t.Helper()
	rt, db := newTestRouter(t)
	ctx := context.Background()
	for i := range perfApps {
		name := fmt.Sprintf("app-%02d", i)
		svc := store.DesiredService{Name: name, Image: "img:v1", Port: 8080, Replicas: 1, Domains: []string{name + ".example.test"}}
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if err := db.UpsertConditions(ctx, applicationControllerName(name), []reconcile.Condition{{
			Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Running",
		}}); err != nil {
			t.Fatal(err)
		}
	}
	fake := &countingInspector{fakeExecAppRuntime: &fakeExecAppRuntime{}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return fake, nil }
	rt.preview = preview.New(preview.Config{Enabled: true, DefaultMode: preview.ModeOff}, preview.Deps{
		Store: preview.NewSQLStore(db), DataDir: t.TempDir(),
	})
	return rt, db, fake, loginTestSession(t, rt, db)
}

func perfGet(t *testing.T, rt *Router, db *store.DB, cookie *http.Cookie, path string) (int64, time.Duration) {
	t.Helper()
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
	req.AddCookie(cookie)
	rec := httptest.NewRecorder()
	before := db.Metrics().Queries
	start := time.Now()
	rt.Handler().ServeHTTP(rec, req)
	took := time.Since(start)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body.String())
	}
	return db.Metrics().Queries - before, took
}

func TestAppsListStaysCheapWithManyApps(t *testing.T) {
	rt, db, fake, cookie := perfFixture(t)
	for _, path := range []string{
		"/api/v1/apps?limit=100&status=running",
		"/api/v1/apps?limit=100&status=running",
		"/api/v1/apps-summary",
	} {
		n, took := perfGet(t, rt, db, cookie, path)
		t.Logf("GET %s: %d statements, %s, %d docker calls", path, n, took, fake.calls.Load())
		if n == 0 || n > perfMaxStatements {
			t.Errorf("GET %s ran %d statements, want 1..%d", path, n, perfMaxStatements)
		}
		if took > perfMaxLatency {
			t.Errorf("GET %s took %s, want under %s", path, took, perfMaxLatency)
		}
	}
	rt.appSummaryCache.wait()
	if got := fake.calls.Load(); got > perfApps {
		t.Errorf("docker inspect calls = %d, want at most one per app", got)
	}
}
