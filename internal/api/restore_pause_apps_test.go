package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/scheduledtask"
	"github.com/glincker/levelrail/internal/store"
)

// pauseRuntime fails to stop the app named broken.
type pauseRuntime struct {
	fakeMoveVolumeRuntime
	broken string
	node   string
	seen   *nodeLog
}

// nodeLog records on which servers the containers of an app were looked for.
type nodeLog struct {
	mu    sync.Mutex
	nodes map[string]bool
	// job names a running job container, set before the first request.
	job string
}

func (l *nodeLog) add(app, node string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.nodes[app+"@"+node] = true
}

func (l *nodeLog) has(app, node string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.nodes[app+"@"+node]
}

func (f *pauseRuntime) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	f.seen.add(strings.TrimSuffix(prefix, "-"), f.node)
	if f.seen.job != "" && strings.HasPrefix(f.seen.job, prefix) {
		return []docker.ContainerState{{ID: "job", Name: f.seen.job, Running: true}}, nil
	}
	if f.broken != "" && prefix == f.broken+"-" {
		return nil, errors.New("daemon unreachable")
	}
	return nil, nil
}

// pauseRestoreRunner records which apps were stopped when the data would be overwritten.
type pauseRestoreRunner struct {
	db      *store.DB
	fail    error
	stopped chan []string
	// during runs while the data would be overwritten.
	during *func()
}

func (p pauseRestoreRunner) RunRestore(ctx context.Context, id, database, backupID, _, _ string) error {
	if err := p.db.StartRestoreHistory(ctx, store.RestoreHistory{ID: id, DatabaseName: database, BackupHistoryID: backupID, StartedAt: time.Now().UTC().Format(time.RFC3339)}); err != nil {
		return err
	}
	err := backup.RunPreRestore(ctx)
	if err == nil {
		svcs, lerr := p.db.ListDesiredServices(ctx)
		if lerr != nil {
			return lerr
		}
		var down []string
		for _, s := range svcs {
			if s.Suspended {
				down = append(down, s.Name)
			}
		}
		p.stopped <- down
		if *p.during != nil {
			(*p.during)()
		}
		err = p.fail
	}
	status, msg := store.BackupStatusSucceeded, ""
	if err != nil {
		status, msg = store.BackupStatusFailed, err.Error()
	}
	if ferr := p.db.FinishRestoreHistory(context.WithoutCancel(ctx), id, status, msg, time.Now().UTC().Format(time.RFC3339)); ferr != nil {
		return ferr
	}
	return err
}

type pauseHarness struct {
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
	runner pauseRestoreRunner
	seen   *nodeLog
}

// newPauseHarness has database main used by the running apps web and worker and the stopped app old.
func newPauseHarness(t *testing.T, broken string, restoreErr error) pauseHarness {
	t.Helper()
	db := openTestDB(t)
	ctx := context.Background()
	runner := pauseRestoreRunner{db: db, fail: restoreErr, stopped: make(chan []string, 1), during: new(func())}
	seen := &nodeLog{nodes: map[string]bool{}}
	rt := NewRouter(discardLogger(), testBrand(), db, WithRestoreRunner(runner),
		WithExecRuntime(func(node string) (docker.Runtime, error) {
			return &pauseRuntime{broken: broken, node: node, seen: seen}, nil
		}))
	h := pauseHarness{rt: rt, db: db, cookie: loginTestSession(t, rt, db), runner: runner, seen: seen}
	seedRedisDatabaseForTest(t, db)
	seedBackupTargetForAPI(t, db)
	seedSucceededBackupForAPI(t, db, "main")
	for _, name := range []string{"old", "web", "worker"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1", DatabaseEnv: map[string]store.DatabaseEnvRef{"URL": {Database: "main"}}}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.UpdateServiceSuspended(ctx, "old", true); err != nil {
		t.Fatal(err)
	}
	return h
}

func (h pauseHarness) post(t *testing.T, body string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, h.rt, h.cookie, http.MethodPost, "/api/v1/databases/main/restore", body)
}

// settled waits until the run released the database, after which no app changes again.
func (h pauseHarness) settled(t *testing.T) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		if _, release, err := backup.LockRestore(context.Background(), databaseContainerName("main")); err == nil {
			release()
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("restore never ended")
		}
	}
}

func (h pauseHarness) suspended(t *testing.T, name string) bool {
	t.Helper()
	svc, err := h.db.GetDesiredService(context.Background(), name)
	if err != nil {
		t.Fatal(err)
	}
	return svc.Suspended
}

func TestTriggerRestore_PauseApps(t *testing.T) {
	for _, restoreErr := range []error{nil, errors.New("load failed")} {
		h := newPauseHarness(t, "", restoreErr)
		rec := h.post(t, `{"backup_id":"bkh_1","pause_apps":true}`)
		if rec.Code != http.StatusAccepted {
			t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
		}
		var got restoreHistoryResource
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if strings.Join(got.PausedApps, ",") != "web,worker" {
			t.Errorf("paused_apps = %v", got.PausedApps)
		}
		h.settled(t)
		select {
		case down := <-h.runner.stopped:
			if len(down) != 3 {
				t.Errorf("stopped during restore = %v, want all three", down)
			}
		default:
			t.Fatal("restore did not reach the data")
		}
		if h.suspended(t, "web") || h.suspended(t, "worker") || !h.suspended(t, "old") {
			t.Errorf("after restore (err %v): web and worker should run, old should stay stopped", restoreErr)
		}
	}
}

// restoreWhile runs a restore that pauses apps, with during called while the data is replaced.
func (h pauseHarness) restoreWhile(t *testing.T, during func()) {
	t.Helper()
	*h.runner.during = during
	if rec := h.post(t, `{"backup_id":"bkh_1","pause_apps":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	h.settled(t)
	if len(h.runner.stopped) != 1 {
		t.Fatal("restore did not reach the data")
	}
}

func (h pauseHarness) history(t *testing.T, token string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodGet, "/api/v1/databases/main/restores", "", token))
	if rec.Code != http.StatusOK {
		t.Fatalf("history = %d %s", rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func TestTriggerRestore_PauseAppsChecksApprovalBeforeTheStart(t *testing.T) {
	h := newPauseHarness(t, "", nil)
	ctx := context.Background()
	h.restoreWhile(t, func() {
		// A change saved after the plan, in an environment that needs approval.
		protectWebEnvironment(t, h.db)
		if err := h.db.MarkServicesEnvDirty(ctx, []string{"web"}); err != nil {
			t.Error(err)
		}
	})
	if !h.suspended(t, "web") || h.suspended(t, "worker") {
		t.Fatal("web should stay stopped until its change is approved, worker should run")
	}
	events, err := h.db.ListAppEvents(ctx, "web", nil, time.Time{}, []string{store.AppEventSuspend}, 1)
	if err != nil || len(events) != 1 || events[0].Title != store.EventRestoreLeftStopped {
		t.Errorf("newest event = %+v, %v", events, err)
	}

	admin := seedMatrixToken(t, h.db, "admin", []string{AbilityRoot})
	if got := h.history(t, admin); !strings.Contains(got, "start them by hand: web") {
		t.Errorf("history for an admin = %s, want web named", got)
	}
	limited := seedMatrixToken(t, h.db, "limited", []string{AbilityRoot})
	if err := h.db.SavePolicy(ctx, denyPolicyWithID("pol_read", AbilityRead, "app:web")); err != nil {
		t.Fatal(err)
	}
	if err := h.db.AttachPolicy(ctx, "att_read", "pol_read", store.PrincipalTypeToken, "limited"); err != nil {
		t.Fatal(err)
	}
	if got := h.history(t, limited); strings.Contains(got, "web") || !strings.Contains(got, "ask an administrator") {
		t.Errorf("history for a caller without web = %s, want it unnamed", got)
	}
}

func TestTriggerRestore_PauseAppsHoldsStartsAndKeepsStops(t *testing.T) {
	h := newPauseHarness(t, "", nil)
	ctx := context.Background()
	for _, err := range []error{
		h.db.SetAppSleepIdle(ctx, "old", 30, time.Now()),
		h.db.SetAppSleeping(ctx, "old", true, time.Now()),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	h.restoreWhile(t, func() {
		for _, name := range []string{"web", "old"} {
			if rec := do(t, h.rt, h.cookie, http.MethodPost, "/api/v1/apps/"+name+"/start", ""); rec.Code != http.StatusConflict {
				t.Errorf("start of %s = %d %s, want 409", name, rec.Code, rec.Body.String())
			}
		}
		if rec := do(t, h.rt, h.cookie, http.MethodPost, "/api/v1/apps/worker/stop", ""); rec.Code != http.StatusOK {
			t.Errorf("stop = %d %s", rec.Code, rec.Body.String())
		}
	})
	if h.suspended(t, "web") || !h.suspended(t, "worker") || !h.suspended(t, "old") {
		t.Error("web should run, worker was stopped by hand, old should sleep again")
	}
	if a, err := h.db.GetAppSleep(ctx, "old"); err != nil || !a.Sleeping {
		t.Errorf("sleep = %+v, %v, want still asleep", a, err)
	}
}

func TestTriggerRestore_PauseAppsStopsEveryServer(t *testing.T) {
	h := newPauseHarness(t, "", nil)
	if err := h.db.UpdateServiceReplicaNodes(context.Background(), "web", []string{"node_a", "node_b"}); err != nil {
		t.Fatal(err)
	}
	// Not in the placement any more, but a rollout may still drain a container there.
	for id, status := range map[string]store.NodeStatus{"node_old": store.NodeStatusOnline, "node_off": store.NodeStatusOffline} {
		if err := h.db.SaveNode(context.Background(), store.Node{ID: id, Name: id, Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	h.restoreWhile(t, func() {
		if h.seen.has("web", "node_off") {
			t.Error("an offline server was asked")
		}
		for _, node := range []string{"", "node_a", "node_b", "node_old"} {
			if !h.seen.has("web", node) {
				t.Errorf("containers on server %q were not stopped before the restore", node)
			}
		}
	})
}

func TestTriggerRestore_PauseAppsOffByDefault(t *testing.T) {
	h := newPauseHarness(t, "", nil)
	if rec := h.post(t, `{"backup_id":"bkh_1"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	h.settled(t)
	if down := <-h.runner.stopped; strings.Join(down, ",") != "old" {
		t.Errorf("stopped during restore = %v, want only old", down)
	}
}

func TestTriggerRestore_PauseAppsStopFailure(t *testing.T) {
	h := newPauseHarness(t, "worker", nil)
	if rec := h.post(t, `{"backup_id":"bkh_1","pause_apps":true}`); rec.Code != http.StatusAccepted {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	h.settled(t)
	if len(h.runner.stopped) != 0 {
		t.Error("restore touched the data although an app could not be stopped")
	}
	if h.suspended(t, "web") || h.suspended(t, "worker") {
		t.Error("apps left stopped")
	}
	rows, err := h.db.ListRestoreHistory(context.Background(), "main")
	if err != nil || len(rows) != 1 || rows[0].Error != msgRestoreStopFailed {
		t.Errorf("history = %+v, %v, want an error that names no app", rows, err)
	}
	for _, name := range []string{"web", "worker"} {
		if held, err := h.db.RestorePauseHeld(context.Background(), name); err != nil || held {
			t.Errorf("%s still held = %v, %v", name, held, err)
		}
	}
}

func TestTriggerRestore_PauseAppsRefusedWhileAJobRuns(t *testing.T) {
	const body = `{"backup_id":"bkh_1","pause_apps":true}`
	openRun := func(app string) func(*testing.T, pauseHarness) {
		return func(t *testing.T, h pauseHarness) {
			ctx := context.Background()
			if err := h.db.SaveScheduledTask(ctx, store.ScheduledTask{ID: "sct_1", ServiceName: app, Command: []string{"sync"}, Schedule: "0 3 * * *", Enabled: true}); err != nil {
				t.Fatal(err)
			}
			if err := h.db.CreateScheduledTaskRun(ctx, store.ScheduledTaskRun{
				ID: "jr_1", TaskID: "sct_1", ServiceName: app, Trigger: store.ScheduledTaskTriggerManual,
				Status: store.ScheduledTaskStatusRunning, StartedAt: time.Now(), Mode: store.ScheduledTaskModeFresh,
			}); err != nil {
				t.Fatal(err)
			}
		}
	}
	container := func(name string) func(*testing.T, pauseHarness) {
		return func(_ *testing.T, h pauseHarness) {
			h.rt.scheduledTaskRunner = &scheduledtask.Runner{NamePrefix: "lr"}
			h.seen.job = name
		}
	}
	for name, tc := range map[string]struct {
		setup func(*testing.T, pauseHarness)
		busy  string
	}{
		"open run":                {openRun("worker"), "worker"},
		"run of a stopped app":    {openRun("old"), "old"},
		"container without a run": {container("lr-job-web-jr-1"), "web"},
		"job of another app":      {container("lr-job-web-api-jr-1"), ""},
	} {
		t.Run(name, func(t *testing.T) {
			h := newPauseHarness(t, "", nil)
			tc.setup(t, h)
			if tc.busy == "" {
				if rec := h.post(t, body); rec.Code != http.StatusAccepted {
					t.Fatalf("status = %d %s, want it accepted", rec.Code, rec.Body.String())
				}
				h.settled(t)
				return
			}
			token := seedMatrixToken(t, h.db, "limited", []string{AbilityRoot})
			if err := h.db.SavePolicy(context.Background(), denyPolicyWithID("pol_read", AbilityRead, "app:"+tc.busy)); err != nil {
				t.Fatal(err)
			}
			if err := h.db.AttachPolicy(context.Background(), "att_read", "pol_read", store.PrincipalTypeToken, "limited"); err != nil {
				t.Fatal(err)
			}
			limited := httptest.NewRecorder()
			h.rt.Handler().ServeHTTP(limited, bearerRequest(http.MethodPost, "/api/v1/databases/main/restore", body, token))
			if limited.Code != http.StatusConflict || strings.Contains(limited.Body.String(), "Apps with a running job") {
				t.Errorf("caller without %s: %d %s, want 409 that names no app", tc.busy, limited.Code, limited.Body.String())
			}
			if rec := h.post(t, body); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "running job: "+tc.busy) {
				t.Errorf("admin: %d %s, want 409 that names %s", rec.Code, rec.Body.String(), tc.busy)
			}
			if h.suspended(t, "web") || h.suspended(t, "worker") || len(h.runner.stopped) != 0 {
				t.Error("a refused restore changed something")
			}
		})
	}
}

func TestTriggerRestore_PauseAppsNeedsRightsOnEveryApp(t *testing.T) {
	h := newPauseHarness(t, "", nil)
	ctx := context.Background()
	token := seedMatrixToken(t, h.db, "restorer", []string{AbilityRoot})
	if err := h.db.SavePolicy(ctx, denyPolicyWithID("pol_pause", AbilityDeploy, "app:worker")); err != nil {
		t.Fatal(err)
	}
	if err := h.db.AttachPolicy(ctx, "att_pause", "pol_pause", store.PrincipalTypeToken, "restorer"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.rt.Handler().ServeHTTP(rec, bearerRequest(http.MethodPost, "/api/v1/databases/main/restore", `{"backup_id":"bkh_1","pause_apps":true}`, token))
	if rec.Code != http.StatusForbidden || strings.Contains(rec.Body.String(), "worker") {
		t.Fatalf("status = %d %s, want 403 that names no app", rec.Code, rec.Body.String())
	}
	if h.suspended(t, "web") || h.suspended(t, "worker") {
		t.Error("an app was stopped by a refused request")
	}
}

func denyPolicyWithID(id, action, resource string) store.Policy {
	p := denyPolicy(id, action, resource)
	p.ID = id
	return p
}
