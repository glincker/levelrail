package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const (
	captureTarget  = "/api/v1/apps/web/api-changes/capture"
	pageRunTarget  = "/api/v1/apps/web/page-check/run"
	smallAPIOfTest = `{"openapi":"3.0.0","paths":{"/a":{"get":{}}}}`
)

type checkRuntime struct {
	docker.Runtime
	state *docker.ContainerState
}

func (c checkRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return c.state, nil
}

// checkedApp serves a start page and an API document, and counts what was read.
type checkedApp struct {
	mu   sync.Mutex
	hits map[string]int
}

func (a *checkedApp) count(path string) int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.hits[path]
}

func newCheckedApp(t *testing.T, rt *Router, document string) *checkedApp {
	t.Helper()
	app := &checkedApp{hits: map[string]int{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		app.mu.Lock()
		app.hits[r.URL.Path]++
		app.mu.Unlock()
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html")
			_, _ = w.Write([]byte("<p>hi</p>"))
		case "/openapi.json":
			_, _ = w.Write([]byte(document))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	port, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatal(err)
	}
	run := checkRuntime{state: &docker.ContainerState{ID: "c1", Running: true, Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: port}}}}
	rt.execRuntime = func(string) (docker.Runtime, error) { return run, nil }
	rt.dataDir = t.TempDir()
	return app
}

func seedFinished(t *testing.T, db *store.DB, app, id string, finished time.Time) {
	t.Helper()
	seedTarget(t, db, store.DeployAttempt{ID: id, ServiceName: app, Image: "nginx:1"})
	// Saving a row never stores a finish time, only finishing it does.
	if err := db.FinishDeployAttempt(context.Background(), id, store.DeployAttemptStatusSucceeded, finished, ""); err != nil {
		t.Fatal(err)
	}
}

func hasCheck(t *testing.T, rt *Router, app, kind string) bool {
	t.Helper()
	p, err := rt.checkFile(app, "dep_1", kind)
	if err != nil {
		t.Fatal(err)
	}
	_, err = os.Stat(p)
	return err == nil
}

func TestDeployCheckSampler_DoesNotRetryADocumentThatCrashedIt(t *testing.T) {
	t.Parallel()
	rt, db, cookie := newGateRouter(t)
	app := newCheckedApp(t, rt, smallAPIOfTest)
	now := time.Now()
	seedFinished(t, db, "web", "dep_1", now.Add(-time.Minute))
	// What a process that died while reading the document leaves behind.
	if err := rt.saveCheck("web", "dep_1", checkKindAttempt, struct{}{}); err != nil {
		t.Fatal(err)
	}

	if err := rt.sampleDeployChecks(context.Background(), now); err != nil {
		t.Fatal(err)
	}

	if n := app.count("/openapi.json"); n != 0 {
		t.Errorf("the document was read %d times, want 0", n)
	}
	if !hasCheck(t, rt, "web", checkKindPage) {
		t.Error("the page check must still run")
	}

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, captureTarget, ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"found"`) {
		t.Fatalf("capture by hand = %d %s", rec.Code, rec.Body.String())
	}
	if hasCheck(t, rt, "web", checkKindAttempt) {
		t.Error("the marker must go once the read ends")
	}
}

func TestDeployCheckByHand_OnePerAppAndAFewInTotal(t *testing.T) {
	t.Setenv("APP_DEPLOY_CHECK_CONCURRENCY", "1")
	rt, db, cookie := newGateRouter(t)
	app := newCheckedApp(t, rt, smallAPIOfTest)
	now := time.Now()
	seedFinished(t, db, "web", "dep_1", now.Add(-time.Minute))
	post := func(target string) *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, target, ""))
	}
	hold := func(name string) func() {
		t.Helper()
		release, err := rt.deployChecks.try(name)
		if err != nil {
			t.Fatal(err)
		}
		return release
	}

	release := hold("web")
	for _, target := range []string{captureTarget, pageRunTarget} {
		if rec := post(target); rec.Code != http.StatusConflict {
			t.Errorf("%s while the app is checked = %d, want 409", target, rec.Code)
		}
	}
	release()

	release = hold("other")
	for _, target := range []string{captureTarget, pageRunTarget} {
		if rec := post(target); rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%s with no slot left = %d, Retry-After %q", target, rec.Code, rec.Header().Get("Retry-After"))
		}
	}
	// The sampler shares the slots, so it waits as well.
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	_ = rt.sampleDeployChecks(ctx, now)
	if n := app.count("/") + app.count("/openapi.json"); n != 0 {
		t.Errorf("the app was read %d times without a slot", n)
	}
	release()

	for _, target := range []string{captureTarget, pageRunTarget} {
		if rec := post(target); rec.Code != http.StatusOK {
			t.Errorf("%s = %d %s, want 200 once free", target, rec.Code, rec.Body.String())
		}
	}
}

func TestDeployCheckSampler_ReachesEveryDueApp(t *testing.T) {
	t.Setenv("APP_DEPLOY_CHECK_CONCURRENCY", "1")
	rt, db, _ := newGateRouter(t)
	app := newCheckedApp(t, rt, smallAPIOfTest)
	ctx, now := context.Background(), time.Now()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "aaa", Image: "nginx:1", Port: 80}); err != nil {
		t.Fatal(err)
	}
	seedFinished(t, db, "aaa", "dep_a", now.Add(-30*time.Minute))
	seedFinished(t, db, "web", "dep_1", now.Add(-30*time.Minute))
	// Nothing can be saved for aaa.
	if err := os.MkdirAll(filepath.Join(rt.dataDir, "deploychecks"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(rt.dataDir, "deploychecks", "aaa"), 0o500); err != nil {
		t.Fatal(err)
	}

	if err := rt.sampleDeployChecks(ctx, now); err != nil {
		t.Fatal(err)
	}
	if n := app.count("/"); n != 0 {
		t.Fatalf("deploys outside the window were read %d times", n)
	}

	// The last tick ran for an hour, so both deploys finished during it.
	rt.deployChecks.lastTick = now.Add(-time.Hour)
	if err := rt.sampleDeployChecks(ctx, now); err != nil {
		t.Fatal(err)
	}
	if !hasCheck(t, rt, "web", checkKindContract) || !hasCheck(t, rt, "web", checkKindPage) {
		t.Error("web was not checked after a slow tick with a failing app before it")
	}
}

func TestDeployCheckStore_DamagedFileCountsAsMissing(t *testing.T) {
	t.Parallel()
	rt, db, _ := newGateRouter(t)
	app := newCheckedApp(t, rt, smallAPIOfTest)
	now := time.Now()
	seedFinished(t, db, "web", "dep_1", now.Add(-time.Minute))
	p, err := rt.checkFile("web", "dep_1", checkKindContract)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"state":"fou`), 0o600); err != nil {
		t.Fatal(err)
	}
	var c storedContract
	if found, err := rt.loadCheck("web", "dep_1", checkKindContract, &c); found || err != nil || c.State != "" {
		t.Fatalf("damaged file: found %v, err %v, state %q", found, err, c.State)
	}

	if err := rt.sampleDeployChecks(context.Background(), now); err != nil {
		t.Fatal(err)
	}

	if found, err := rt.loadCheck("web", "dep_1", checkKindContract, &c); !found || err != nil || c.State != contractFound {
		t.Fatalf("after a sample: found %v, err %v, state %q", found, err, c.State)
	}
	if app.count("/openapi.json") != 1 {
		t.Errorf("reads = %d, want 1", app.count("/openapi.json"))
	}
}

func TestDeployCheckStore_ParallelSavesLeaveOneWholeFile(t *testing.T) {
	t.Parallel()
	rt, _, _ := newGateRouter(t)
	rt.dataDir = t.TempDir()
	errs := make([]error, 20)
	var wg sync.WaitGroup
	for i := range errs {
		wg.Go(func() {
			errs[i] = rt.saveCheck("web", "dep_1", checkKindContract, storedContract{State: contractFound, Message: strings.Repeat("x", 1000*(i+1))})
		})
	}
	wg.Wait()
	if err := errors.Join(errs...); err != nil {
		t.Fatal(err)
	}
	var c storedContract
	if found, err := rt.loadCheck("web", "dep_1", checkKindContract, &c); !found || err != nil {
		t.Fatalf("found %v, err %v", found, err)
	}
	entries, err := os.ReadDir(filepath.Join(rt.dataDir, "deploychecks", "web"))
	if err != nil || len(entries) != 1 {
		t.Fatalf("files = %v, err %v, want only the result", entries, err)
	}
}

func TestCaptureAPIContract_TooLargeToStore(t *testing.T) {
	t.Setenv("APP_DEPLOY_CHECK_MAX_BYTES", "400")
	rt, db, cookie := newGateRouter(t)
	paths := make([]string, 50)
	for i := range paths {
		paths[i] = fmt.Sprintf(`"/a/x%d":{"get":{}}`, i)
	}
	newCheckedApp(t, rt, `{"openapi":"3.0.0","paths":{`+strings.Join(paths, ",")+`}}`)
	seedFinished(t, db, "web", "dep_1", time.Now().Add(-time.Minute))

	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, captureTarget, ""))

	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"no_document"`) || !strings.Contains(rec.Body.String(), "too large to store") {
		t.Fatalf("capture = %d %s", rec.Code, rec.Body.String())
	}
	var c storedContract
	if found, err := rt.loadCheck("web", "dep_1", checkKindContract, &c); !found || err != nil || c.State != contractNoDocument {
		t.Fatalf("stored: found %v, err %v, state %q", found, err, c.State)
	}
}

func TestPurgeRecentlyDeleted_RemovesDeployChecks(t *testing.T) {
	t.Parallel()
	rt, db := newTestRouter(t)
	rt.dataDir = t.TempDir()
	cookie := loginTestSession(t, rt, db)
	for _, name := range []string{"web", "keep"} {
		if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: name, Image: "levelrail/web:1", Port: 3000}); err != nil {
			t.Fatal(err)
		}
		if err := rt.saveCheck(name, "dep_1", checkKindPage, storedPage{}); err != nil {
			t.Fatal(err)
		}
	}

	if rec := serve(rt, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/web", `{"confirm":"web"}`)); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if !hasCheck(t, rt, "web", checkKindPage) {
		t.Error("a delete that can be undone must keep the results")
	}
	if rec := serve(rt, authedRequest(t, cookie, http.MethodDelete, "/api/v1/recently-deleted/app/web", `{"confirm":"web"}`)); rec.Code != http.StatusOK {
		t.Fatalf("purge = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(rt.dataDir, "deploychecks", "web")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("results after purge: %v, want none", err)
	}
	if !hasCheck(t, rt, "keep", checkKindPage) {
		t.Error("another app's results were removed")
	}
}
