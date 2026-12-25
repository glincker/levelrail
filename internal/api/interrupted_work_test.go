package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

const cutOffCopyName = "app-web-data-safety-0123456789ab"

// cutOffStarted is after the test app is created, or the work would count as that of an older app with its name.
var cutOffStarted = time.Now().Add(time.Hour).UTC().Format(time.RFC3339)

// fakeCutOffRuntime answers like a server that holds one safety copy with the marks of restore run.
type fakeCutOffRuntime struct {
	fakeMoveVolumeRuntime
	run      string
	complete bool
	volumes  []string
	wiped    chan struct{}
	// listErr fails the search for containers that are left over.
	listErr error
}

func (f *fakeCutOffRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return nil, f.listErr
}

func (f *fakeCutOffRuntime) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) {
	var out []docker.NamedVolume
	for _, v := range f.volumes {
		out = append(out, docker.NamedVolume{Name: v})
	}
	return out, nil
}

func (f *fakeCutOffRuntime) Exec(ctx context.Context, id string, cmd []string) (io.ReadCloser, error) {
	script, out := strings.Join(cmd, " "), ""
	switch {
	case strings.Contains(script, "cat /vol/copy-started.json"),
		strings.Contains(script, "cat /vol/copy-complete.json") && f.complete:
		if f.run != "" {
			out = `{"volume":"app-web-data","run":"` + f.run + `","at":"` + cutOffStarted + `"}`
		}
	case strings.Contains(script, "cat /vol/copy-complete.json"):
	case strings.Contains(script, "wc -l"):
		out = "3\n"
	case strings.Contains(script, "rm -rf"):
		f.wiped <- struct{}{}
	case strings.Contains(script, "test -s"):
	default:
		return f.fakeMoveVolumeRuntime.Exec(ctx, id, cmd)
	}
	return io.NopCloser(strings.NewReader(out)), nil
}

type cutOffServer struct {
	t      *testing.T
	rt     *Router
	db     *store.DB
	cookie *http.Cookie
	fake   *fakeCutOffRuntime
	runner *fakeVolumeRestoreRunner
}

// newCutOffServer has the stopped app web on node_1 and a second server node_2.
func newCutOffServer(t *testing.T) cutOffServer {
	t.Helper()
	fake := &fakeCutOffRuntime{complete: true, run: "rst_1", volumes: []string{"app-web-data", cutOffCopyName}, wiped: make(chan struct{}, 4)}
	fake.volumeContent = string(make([]byte, 1024))
	runner := newFakeVolumeRestoreRunner()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithServiceVolumeRestoreRunner(runner),
		WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
	s := cutOffServer{t: t, rt: rt, db: db, cookie: loginTestSession(t, rt, db), fake: fake, runner: runner}
	seedServiceWithVolume(t, db)
	seedNode(t, db, "node_1", "worker-1")
	seedNode(t, db, "node_2", "worker-2")
	s.must(db.UpdateServiceNode(context.Background(), "web", "node_1"))
	s.must(db.UpdateServiceSuspended(context.Background(), "web", true))
	return s
}

func (s cutOffServer) must(err error) {
	s.t.Helper()
	if err != nil {
		s.t.Fatal(err)
	}
}

func (s cutOffServer) restart() {
	s.t.Helper()
	_, err := s.db.RecoverInterruptedRuns(context.Background(), time.Now())
	s.must(err)
}

func (s cutOffServer) cutOffRestore() {
	s.t.Helper()
	ctx := context.Background()
	target := seedBackupTargetForAPI(s.t, s.db)
	s.must(s.db.StartBackupHistory(ctx, store.BackupHistory{
		ID: "bkh_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		TargetID: target.ID, ObjectKey: "volumes/web/data/1.tar", StartedAt: "2026-08-14T00:00:00Z",
	}))
	s.must(s.db.FinishBackupHistory(ctx, "bkh_1", store.BackupStatusSucceeded, 10, "sum", "", "2026-08-14T00:01:00Z"))
	s.must(s.db.StartRestoreHistory(ctx, store.RestoreHistory{
		ID: "rst_1", ResourceKind: store.BackupResourceKindVolume, ServiceName: "web", VolumeName: "data",
		BackupHistoryID: "bkh_1", StartedAt: cutOffStarted,
	}))
	s.restart()
}

func (s cutOffServer) cutOffMove(steps ...string) {
	s.t.Helper()
	ctx := context.Background()
	s.must(s.db.StartAppVolumeMove(ctx, store.AppVolumeMove{ID: "avm_1", ServiceName: "web", FromNodeID: "node_1", ToNodeID: "node_2", StartedAt: cutOffStarted}))
	var all []store.AppVolumeMoveStep
	for _, name := range steps {
		all = append(all, store.AppVolumeMoveStep{Name: name, Status: store.BackupStatusSucceeded})
	}
	all[len(all)-1].Status = store.BackupStatusRunning
	s.must(s.db.UpdateAppVolumeMoveSteps(ctx, "avm_1", all))
	s.restart()
}

func (s cutOffServer) work() interruptedAppResource {
	s.t.Helper()
	rec := do(s.t, s.rt, s.cookie, http.MethodGet, "/api/v1/apps/web/interrupted-work", "")
	if rec.Code != http.StatusOK {
		s.t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}
	var out interruptedAppResource
	s.must(json.Unmarshal(rec.Body.Bytes(), &out))
	return out
}

func (s cutOffServer) one() interruptedItem {
	s.t.Helper()
	w := s.work()
	if len(w.Items) != 1 {
		s.t.Fatalf("items = %+v", w.Items)
	}
	return w.Items[0]
}

func (s cutOffServer) decide(item interruptedItem, action string, leave bool) (int, string) {
	s.t.Helper()
	body, err := json.Marshal(resolveInterruptedRequest{ID: item.ID, Action: action, PlanHash: item.PlanHash, LeaveStopped: leave})
	s.must(err)
	rec := do(s.t, s.rt, s.cookie, http.MethodPost, "/api/v1/apps/web/interrupted-work", string(body))
	return rec.Code, rec.Body.String()
}

func (s cutOffServer) ended() interruptedAppResource {
	s.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if w := s.work(); w.Run != nil && w.Run.State != interruptedRunRunning {
			return w
		}
		time.Sleep(5 * time.Millisecond)
	}
	s.t.Fatal("the action did not end")
	return interruptedAppResource{}
}

func (s cutOffServer) app() store.DesiredService {
	s.t.Helper()
	svc, err := s.db.GetDesiredService(context.Background(), "web")
	s.must(err)
	return *svc
}

func actionNames(it interruptedItem) string {
	var out []string
	for _, a := range it.Actions {
		out = append(out, a.Action)
	}
	return strings.Join(out, " ")
}

func TestInterruptedMove_Detect(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		node           string
		steps          []string
		state, actions string
		stopped        bool
	}{
		"while a volume was copied":  {"node_1", []string{"stop_app", "move_volume:app-web-data"}, interruptedSourceComplete, "start finish", false},
		"after the placement change": {"node_2", []string{"stop_app", "move_volume:app-web-data", "update_placement"}, interruptedTargetComplete, "start", false},
		"placed by hand since":       {"node_2", []string{"stop_app", "move_volume:app-web-data"}, interruptedPlacedAnew, "start", false},
		"stopped by hand before":     {"node_1", []string{moveStepWasStopped, "stop_app"}, interruptedSourceComplete, "start finish", true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newCutOffServer(t)
			s.must(s.db.UpdateServiceNode(context.Background(), "web", tc.node))
			s.cutOffMove(tc.steps...)
			it := s.one()
			if it.State != tc.state || actionNames(it) != tc.actions || it.WasStopped != tc.stopped || it.PlanHash == "" {
				t.Errorf("item = %+v", it)
			}
			if rec := do(t, s.rt, s.cookie, http.MethodGet, "/api/v1/recovery/interrupted", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "avm_1") {
				t.Errorf("list: %d %s", rec.Code, rec.Body.String())
			}
			if !s.app().Suspended {
				t.Error("looking must start nothing")
			}
		})
	}
}

func TestInterruptedRestore_Detect(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		change         func(s cutOffServer)
		state, actions string
	}{
		"complete copy":         {func(cutOffServer) {}, interruptedCopyComplete, "put_back again start"},
		"cut off while copying": {func(s cutOffServer) { s.fake.complete = false }, interruptedUntouched, "start again"},
		"copy without a mark":   {func(s cutOffServer) { s.fake.run = "" }, interruptedCopyUnverified, "again start"},
		"copy of a later run":   {func(s cutOffServer) { s.fake.run = "rst_9" }, interruptedNoCopy, "again start"},
		"no copy":               {func(s cutOffServer) { s.fake.volumes = nil }, interruptedNoCopy, "again start"},
		"server does not answer": {func(s cutOffServer) {
			s.must(s.db.UpdateNodeStatus(context.Background(), "node_1", store.NodeStatusOffline))
		}, interruptedNotChecked, ""},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newCutOffServer(t)
			s.cutOffRestore()
			tc.change(s)
			it := s.one()
			if it.State != tc.state || actionNames(it) != tc.actions {
				t.Errorf("state = %s, actions = %q: %s", it.State, actionNames(it), it.Summary)
			}
			if (it.CopyVolume != "") != (tc.state == interruptedCopyComplete) {
				t.Errorf("copy = %q", it.CopyVolume)
			}
			if locked, why := s.rt.unfinishedRestoreLock(cutOffCopyName); !locked || why == "" {
				t.Error("cleanup may delete a copy that is still needed")
			}
		})
	}
}

func TestInterruptedRestore_PutBack(t *testing.T) {
	t.Parallel()
	s := newCutOffServer(t)
	s.cutOffRestore()
	it := s.one()
	if code, body := s.decide(it, interruptedPutBack, false); code != http.StatusAccepted {
		t.Fatalf("put back: %d %s", code, body)
	}
	w := s.ended()
	if w.Run.State != interruptedRunDone || len(w.Items) != 0 || len(s.fake.wiped) != 1 {
		t.Fatalf("run = %+v, items = %+v, writes = %d", w.Run, w.Items, len(s.fake.wiped))
	}
	if s.app().Suspended {
		t.Error("the app was not started")
	}
	if locked, _ := s.rt.unfinishedRestoreLock(cutOffCopyName); locked {
		t.Error("the copy stays locked after the decision")
	}
	if code, body := s.decide(it, interruptedPutBack, false); code != http.StatusConflict || len(s.fake.wiped) != 1 {
		t.Errorf("a repeated confirmation: %d %s", code, body)
	}
}

func TestInterruptedRestore_Again(t *testing.T) {
	t.Parallel()
	s := newCutOffServer(t)
	s.cutOffRestore()
	s.runner.err = io.ErrUnexpectedEOF
	if code, body := s.decide(s.one(), interruptedAgain, false); code != http.StatusAccepted {
		t.Fatalf("again: %d %s", code, body)
	}
	if call := s.runner.awaitCall(t); call.backupHistoryID != "bkh_1" || call.dockerVolumeName != "app-web-data" || call.historyID == "rst_1" {
		t.Errorf("call = %+v", call)
	}
	if w := s.ended(); w.Run.State != interruptedRunFailed || len(w.Items) != 1 || !s.app().Suspended {
		t.Fatalf("a failed restore must stay open and stopped: %+v %+v", w.Run, w.Items)
	}
	s.runner.err = nil
	if code, body := s.decide(s.one(), interruptedAgain, true); code != http.StatusAccepted {
		t.Fatalf("again: %d %s", code, body)
	}
	s.runner.awaitCall(t)
	if w := s.ended(); w.Run.State != interruptedRunDone || len(w.Items) != 0 || !s.app().Suspended {
		t.Errorf("run = %+v, items = %+v, want done and still stopped", w.Run, w.Items)
	}
}

func TestInterruptedMove_StartAndFinish(t *testing.T) {
	t.Parallel()
	t.Run("start on the old server", func(t *testing.T) {
		t.Parallel()
		s := newCutOffServer(t)
		s.cutOffMove("stop_app", "move_volume:app-web-data")
		if code, body := s.decide(s.one(), interruptedStart, false); code != http.StatusOK {
			t.Fatalf("start: %d %s", code, body)
		}
		if svc := s.app(); svc.Suspended || svc.NodeID != "node_1" || len(s.work().Items) != 0 {
			t.Errorf("app = %+v", svc)
		}
	})
	t.Run("finish copies everything again", func(t *testing.T) {
		t.Parallel()
		s := newCutOffServer(t)
		s.cutOffMove("stop_app", "move_volume:app-web-data", "move_volume:app-web-other")
		if code, body := s.decide(s.one(), interruptedFinish, false); code != http.StatusAccepted {
			t.Fatalf("finish: %d %s", code, body)
		}
		w := s.ended()
		if w.Run.State != interruptedRunDone || w.Run.MoveID == "" || len(w.Items) != 0 {
			t.Fatalf("run = %+v, items = %+v", w.Run, w.Items)
		}
		if svc := s.app(); svc.Suspended || svc.NodeID != "node_2" || len(s.fake.gotRestoredBodies()) != 1 {
			t.Errorf("app = %+v, copies = %d", svc, len(s.fake.gotRestoredBodies()))
		}
	})
}

func TestInterruptedWork_Refusals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		before func(s cutOffServer, it *interruptedItem)
		code   int
	}{
		"other plan than shown": {func(_ cutOffServer, it *interruptedItem) { it.PlanHash = "x" }, http.StatusConflict},
		"copy changed since":    {func(s cutOffServer, _ *interruptedItem) { s.fake.complete = false }, http.StatusConflict},
		"started meanwhile": {func(s cutOffServer, _ *interruptedItem) {
			s.must(s.db.UpdateServiceSuspended(store.WithVolumeWorkStart(ctx), "web", false))
		}, http.StatusConflict},
		"server offline": {func(s cutOffServer, _ *interruptedItem) {
			s.must(s.db.UpdateNodeStatus(ctx, "node_1", store.NodeStatusOffline))
		}, http.StatusConflict},
		"move running": {func(s cutOffServer, _ *interruptedItem) {
			_, err := s.db.ExecContext(ctx, `INSERT INTO app_volume_moves (id, service_name, from_node_id, to_node_id, status, error, steps, started_at, finished_at)
				VALUES ('avm_9', 'web', 'node_1', 'node_2', 'running', '', '[]', ?, '')`, cutOffStarted)
			s.must(err)
		}, http.StatusConflict},
		"protected environment": {func(s cutOffServer, _ *interruptedItem) {
			s.must(s.db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: cutOffStarted}))
			s.must(s.db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: cutOffStarted}))
			s.must(s.db.SetServiceEnvironment(ctx, "web", "env-prod"))
		}, 0},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newCutOffServer(t)
			s.cutOffRestore()
			it := s.one()
			tc.before(s, &it)
			code, body := s.decide(it, interruptedPutBack, false)
			if code < http.StatusBadRequest || (tc.code != 0 && code != tc.code) {
				t.Fatalf("status = %d %s", code, body)
			}
			if len(s.fake.wiped) != 0 || s.rt.interruptedRunOf("web") != nil {
				t.Error("a refusal must write nothing and leave no run behind")
			}
			var row string
			s.must(s.db.QueryRowContext(ctx, `SELECT error FROM restore_history WHERE id = 'rst_1'`).Scan(&row))
			if row != store.VolumeRestoreCutOffMessage {
				t.Errorf("the restore no longer waits: %q", row)
			}
		})
	}
}

func TestMoveAppWithVolumes_RefusesASecondMove(t *testing.T) {
	t.Parallel()
	s := newCutOffServer(t)
	s.must(s.db.StartAppVolumeMove(context.Background(), store.AppVolumeMove{ID: "avm_9", ServiceName: "web", FromNodeID: "node_1", ToNodeID: "node_2", StartedAt: cutOffStarted}))
	rec := do(t, s.rt, s.cookie, http.MethodPost, "/api/v1/apps/web/move-with-volumes", `{"node_id":"node_2"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "already running") {
		t.Fatalf("second move: %d %s", rec.Code, rec.Body.String())
	}
}

func TestInterruptedWorkRoutes_RequireAuth(t *testing.T) {
	t.Parallel()
	rt, _ := newTestRouter(t)
	assertRoutesRequireAuth(t, rt, []routeCase{
		{http.MethodGet, "/api/v1/recovery/interrupted"},
		{http.MethodGet, "/api/v1/apps/web/interrupted-work"},
		{http.MethodPost, "/api/v1/apps/web/interrupted-work"},
	})
}

func TestInterruptedRestore_HoldsTheApp(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		before func(s cutOffServer)
	}{
		"waiting":     {func(cutOffServer) {}},
		"in progress": {func(s cutOffServer) { s.must(s.db.ClaimInterruptedRestore(ctx, "rst_1")) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newCutOffServer(t)
			s.cutOffRestore()
			tc.before(s)
			for path, body := range map[string]string{
				"/api/v1/apps/web/start":             "",
				"/api/v1/apps/web/move-with-volumes": `{"node_id":"node_2"}`,
			} {
				if rec := do(t, s.rt, s.cookie, http.MethodPost, path, body); rec.Code != http.StatusConflict {
					t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
				}
			}
			reason, err := s.rt.restartSkipReason(ctx, s.app(), time.Now(), store.AppScheduleActionStart)
			if err != nil || !strings.Contains(reason, holdVolumeWork) {
				t.Errorf("scheduled start: %q, %v", reason, err)
			}
			if !s.app().Suspended {
				t.Error("the app was started")
			}
		})
	}
}

func TestInterruptedRestore_HoldsThePlacement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for name, tc := range map[string]struct {
		method, path, body string
		refused            int
	}{
		"set node": {http.MethodPut, "/api/v1/apps/web/node", `{"node_id":"node_2"}`, http.StatusConflict},
		"drain":    {http.MethodPost, "/api/v1/nodes/node_1/drain?target_node_id=node_2", "", http.StatusMultiStatus},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newCutOffServer(t)
			s.cutOffRestore()
			rec := do(t, s.rt, s.cookie, tc.method, tc.path, tc.body)
			if rec.Code != tc.refused || !strings.Contains(rec.Body.String(), "cut off a volume restore") || s.app().NodeID != "node_1" {
				t.Fatalf("held: %d %s, node = %s", rec.Code, rec.Body.String(), s.app().NodeID)
			}
			// Nothing else brings an app back from a dead server.
			s.must(s.db.UpdateNodeStatus(ctx, "node_1", store.NodeStatusOffline))
			if rec := do(t, s.rt, s.cookie, tc.method, tc.path, tc.body); rec.Code != http.StatusOK || s.app().NodeID != "node_2" {
				t.Errorf("offline server: %d %s, node = %s", rec.Code, rec.Body.String(), s.app().NodeID)
			}
		})
	}
}

func TestVolumeRestoreAndImport_RefusedDuringOtherVolumeWork(t *testing.T) {
	// Not parallel: a running import is known by app name in the whole process, and every test here has an app web.
	ctx := context.Background()
	for name, before := range map[string]func(s cutOffServer){
		"move": func(s cutOffServer) {
			s.must(s.db.EndInterruptedRestores(ctx, "web", "", "decided"))
			s.must(s.db.StartAppVolumeMove(ctx, store.AppVolumeMove{ID: "avm_9", ServiceName: "web", FromNodeID: "node_1", ToNodeID: "node_2", StartedAt: cutOffStarted}))
		},
		"put back": func(s cutOffServer) { s.must(s.db.ClaimInterruptedRestore(ctx, "rst_1")) },
	} {
		t.Run(name, func(t *testing.T) {
			s := newCutOffServer(t)
			s.cutOffRestore()
			before(s)
			for path, body := range map[string]string{
				"/api/v1/apps/web/volumes/data/restore": `{"backup_id":"bkh_1"}`,
				"/api/v1/apps/web/volumes/data/import":  "x",
			} {
				if rec := do(t, s.rt, s.cookie, http.MethodPost, path, body); rec.Code != http.StatusConflict {
					t.Errorf("%s: %d %s", path, rec.Code, rec.Body.String())
				}
			}
			if len(s.runner.calls) != 0 {
				t.Error("the restore was started")
			}
		})
	}
}

func TestVolumeRestore_RefusedDuringAnImport(t *testing.T) {
	// Not parallel, for the same reason.
	s := newCutOffServer(t)
	s.cutOffRestore()
	defer backup.MarkImport("web")()
	rec := do(t, s.rt, s.cookie, http.MethodPost, "/api/v1/apps/web/volumes/data/restore", `{"backup_id":"bkh_1"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "import is running") || len(s.runner.calls) != 0 {
		t.Errorf("restore: %d %s", rec.Code, rec.Body.String())
	}
}

func TestInterruptedRestore_StopsWhenOldWritersCannotBeEnded(t *testing.T) {
	t.Parallel()
	s := newCutOffServer(t)
	s.cutOffRestore()
	s.fake.listErr = io.ErrUnexpectedEOF
	if code, body := s.decide(s.one(), interruptedStart, false); code != http.StatusConflict || !strings.Contains(body, "may still write") {
		t.Errorf("start: %d %s", code, body)
	}
	if len(s.work().Items) != 1 || !s.app().Suspended {
		t.Error("the item must stay open and the app stopped")
	}
}

func TestRestoreFacts(t *testing.T) {
	t.Parallel()
	cut := store.RestoreHistory{ID: "a", Status: store.BackupStatusFailed, Error: store.VolumeRestoreCutOffMessage}
	run := func(status, msg string) store.RestoreHistory {
		return store.RestoreHistory{ID: "a", Status: status, Error: msg}
	}
	failed, unmarked := store.BackupStatusFailed, []backup.SafetyCopy{{Volume: "x"}}
	for name, tc := range map[string]struct {
		runs   []store.RestoreHistory
		copies []backup.SafetyCopy
		want   string
	}{
		"cut off while downloading": {[]store.RestoreHistory{run(failed, store.VolumeRestoreCutOffEarlyMessage)}, nil, interruptedUntouched},
		"nothing was changed":       {[]store.RestoreHistory{run(failed, "no space, nothing was changed")}, nil, interruptedUntouched},
		"put back by itself":        {[]store.RestoreHistory{run(failed, "previous files were put back: x")}, nil, interruptedUntouched},
		"failed without proof":      {[]store.RestoreHistory{run(failed, "short read")}, nil, interruptedNoCopy},
		"put back failed too":       {[]store.RestoreHistory{run(failed, "putting the previous files back also failed")}, unmarked, interruptedCopyUnverified},
		"harmless, then cut off":    {[]store.RestoreHistory{run(failed, "nothing was changed"), cut}, nil, interruptedNoCopy},
	} {
		if got, _ := restoreFacts(tc.runs, tc.copies); got != tc.want {
			t.Errorf("%s: %s, want %s", name, got, tc.want)
		}
	}
}

func TestInterruptedWork_HidesServerNamesFromTeamMembers(t *testing.T) {
	t.Parallel()
	s := newCutOffServer(t)
	s.cutOffMove("stop_app", "move_volume:app-web-data")
	works, err := s.db.ListInterruptedWork(context.Background(), "web")
	s.must(err)
	member := context.WithValue(context.Background(), teamScopeKey{}, &teamScope{})
	it := s.rt.interruptedItemOf(member, s.app(), works[0])
	if it.FromNode != "" || it.ToNode != "" || strings.Contains(it.Summary, "worker-") {
		t.Errorf("item = %+v", it)
	}
}
