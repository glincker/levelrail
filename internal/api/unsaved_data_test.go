package api

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const (
	keepOldID   = "old-container"
	keepNewID   = "new-container"
	keepHelper  = "helper"
	keepFolder1 = "/app/data"
	keepVolume1 = "app-web-data"
)

// fakeKeepEngine is one container with a database in /app/data, and volumes filled through helper containers.
type fakeKeepEngine struct {
	*fakeExecAppRuntime
	mu      sync.Mutex
	name    string
	running bool
	newName string
	volumes map[string][]byte
	target  string
	mode    string
	// faults
	failCopy, failStart, corrupt, failImport bool
	starts                                   int
	gone, failRemove                         bool
	changes                                  []docker.FileChange
	started                                  time.Time
	removed                                  []string
	// onCopy runs once, when the stopped container is read.
	onCopy func()
	// goneOnStop: someone removes the container just before the run stops it.
	goneOnStop bool
}

func (f *fakeKeepEngine) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []docker.ContainerState
	if !f.gone {
		out = append(out, docker.ContainerState{ID: keepOldID, Name: f.name, Image: "img:v1", Running: f.running})
	}
	if f.newName != "" {
		out = append(out, docker.ContainerState{ID: keepNewID, Name: f.newName, Running: true})
	}
	return out, nil
}

func (f *fakeKeepEngine) ContainerFileChanges(context.Context, string) ([]docker.FileChange, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.changes != nil {
		return f.changes, nil
	}
	return []docker.FileChange{{Path: "/app", Kind: docker.FileModified}, {Path: keepFolder1, Kind: docker.FileAdded}, {Path: "/app/data/app.db", Kind: docker.FileAdded}}, nil
}

func (f *fakeKeepEngine) StatContainerPath(_ context.Context, _, p string) (docker.DiffStat, error) {
	if p == "/app/data/app.db" {
		return docker.DiffStat{Mode: 0o644, Size: 5, ModTime: time.Now()}, nil
	}
	return docker.DiffStat{Mode: 0o755 | 1<<31}, nil
}

func (f *fakeKeepEngine) ContainerLayout(context.Context, string) (docker.FilesystemLayout, error) {
	return docker.FilesystemLayout{WorkingDir: "/app"}, nil
}

func (f *fakeKeepEngine) ContainerDataInfo(context.Context, string) (docker.DataInfo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return docker.DataInfo{WorkingDir: "/app", Running: f.running, Started: f.started, Created: time.Unix(1000, 0)}, nil
}

func (f *fakeKeepEngine) CopyFromContainer(context.Context, string, string, int64) (io.ReadCloser, docker.PathStat, error) {
	f.mu.Lock()
	hook := f.onCopy
	if f.running {
		hook = nil
	} else {
		f.onCopy = nil
	}
	f.mu.Unlock()
	if hook != nil {
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failCopy && !f.running {
		return nil, docker.PathStat{}, errors.New("engine went away")
	}
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	_ = tw.WriteHeader(&tar.Header{Name: "data/", Typeflag: tar.TypeDir, Mode: 0o700, Uid: 0, Gid: 0})
	_ = tw.WriteHeader(&tar.Header{Name: "data/app.db", Typeflag: tar.TypeReg, Mode: 0o644, Size: 5})
	_, _ = tw.Write([]byte("hello"))
	_ = tw.Close()
	return io.NopCloser(&buf), docker.PathStat{}, nil
}

func (f *fakeKeepEngine) CopyToContainer(context.Context, string, string, io.Reader, int64) error {
	return errors.New("not used")
}

func (f *fakeKeepEngine) VolumeExists(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	_, ok := f.volumes[name]
	return ok, nil
}

func (f *fakeKeepEngine) EnsureVolume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.volumes[name] = nil
	return nil
}

func (f *fakeKeepEngine) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) {
	return nil, nil
}

func (f *fakeKeepEngine) RemoveVolume(_ context.Context, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.volumes, name)
	return nil
}

func (f *fakeKeepEngine) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.target = spec.Volumes[0].Name
	return keepHelper, nil
}

func (f *fakeKeepEngine) Start(_ context.Context, id string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != keepOldID {
		return nil
	}
	if f.failStart {
		return errors.New("cannot start")
	}
	f.starts++
	f.running, f.started = true, f.started.Add(time.Hour)
	return nil
}

func (f *fakeKeepEngine) Remove(_ context.Context, id string, _ bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id != keepOldID {
		return nil
	}
	if f.failRemove || f.running {
		return errors.New("cannot remove")
	}
	f.gone, f.removed = true, append(f.removed, id)
	return nil
}

func (f *fakeKeepEngine) Stop(context.Context, string, time.Duration) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.running = false
	if f.goneOnStop {
		f.gone = true
		return errors.New("no such container")
	}
	return nil
}

func (f *fakeKeepEngine) ExecWithInput(_ context.Context, _ string, _ []string, in io.Reader) (io.ReadCloser, error) {
	raw, err := io.ReadAll(in)
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failImport {
		return nil, errors.New("no space left on device")
	}
	f.volumes[f.target] = raw
	return io.NopCloser(strings.NewReader("")), err
}

func (f *fakeKeepEngine) Exec(_ context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if cmd[0] == "chmod" {
		f.mode = cmd[1]
	}
	if cmd[0] != "tar" {
		return io.NopCloser(strings.NewReader("")), nil
	}
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(zw)
	mode := int64(0o755)
	if f.mode == "700" {
		mode = 0o700
	}
	_ = tw.WriteHeader(&tar.Header{Name: "./", Typeflag: tar.TypeDir, Mode: mode})
	tr := tar.NewReader(bytes.NewReader(f.volumes[f.target]))
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		body, _ := io.ReadAll(tr)
		if f.corrupt {
			body = bytes.ToUpper(body)
		}
		h.Name = "./" + h.Name
		_ = tw.WriteHeader(h)
		_, _ = tw.Write(body)
	}
	_ = tw.Close()
	_ = zw.Close()
	return io.NopCloser(&buf), nil
}

type keepFixture struct {
	rt     *Router
	db     *store.DB
	eng    *fakeKeepEngine
	cookie *http.Cookie
}

// Tests that plan or copy are not parallel: the mark of a running copy is process-wide by app name, as it has to
// be, and other tests use the same name.
func newKeepFixture(t *testing.T) *keepFixture {
	t.Helper()
	rt, db := newTestRouter(t)
	seedApp(t, db, "web")
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	eng := &fakeKeepEngine{fakeExecAppRuntime: &fakeExecAppRuntime{}, name: unsavedRelease(*svc), running: true, started: time.Unix(1000, 0), volumes: map[string][]byte{}}
	rt.containers, rt.orphanedVolumes, rt.dataDir = eng, eng, t.TempDir()
	rt.execRuntime = func(string) (docker.Runtime, error) { return eng, nil }
	rt.unsaved.free = func() (int64, error) { return 1 << 40, nil }
	return &keepFixture{rt: rt, db: db, eng: eng, cookie: loginTestSession(t, rt, db)}
}

func (f *keepFixture) do(t *testing.T, method, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, authedRequest(t, f.cookie, method, path, body))
	return rec
}

func (f *keepFixture) plan(t *testing.T) keepPlanResource {
	t.Helper()
	rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data/plan", "")
	var out keepPlanResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("plan = %d %s", rec.Code, rec.Body.String())
	}
	return out
}

func (f *keepFixture) service(t *testing.T) store.DesiredService {
	t.Helper()
	svc, err := f.db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	return *svc
}

func (f *keepFixture) waitRun(t *testing.T, done func(unsavedRun) bool) unsavedRun {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if run := f.rt.unsavedRunOf("web"); run != nil && done(*run) {
			return *run
		}
	}
	t.Fatalf("run did not get there: %+v", f.rt.unsavedRunOf("web"))
	return unsavedRun{}
}

func (f *keepFixture) keep(t *testing.T) {
	t.Helper()
	p := f.plan(t)
	if rec := f.do(t, http.MethodPost, "/api/v1/apps/web/unsaved-data/keep", `{"plan_hash":"`+p.Hash+`"}`); rec.Code != http.StatusAccepted {
		t.Fatalf("keep = %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnsavedData_FindsTheDatabase(t *testing.T) {
	f := newKeepFixture(t)
	rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data", "")
	var got unsavedDataResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got.Status != unsavedFound || len(got.Folders) != 1 || got.Folders[0].Path != keepFolder1 || got.Bytes != 5 || !got.CanKeep {
		t.Errorf("got %+v", got)
	}
	f.eng.running = false
	if rec = f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data?refresh=true", ""); !strings.Contains(rec.Body.String(), `"status":"found"`) {
		t.Errorf("a second check right away must reuse the last one: %s", rec.Body.String())
	}
	f.rt.forgetUnsaved("web")
	rec = f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data?refresh=true", "")
	if !strings.Contains(rec.Body.String(), `"status":"not_checked"`) {
		t.Errorf("a stopped app must read as not checked: %s", rec.Body.String())
	}
}

func TestKeepUnsavedData_CopiesThenRestarts(t *testing.T) {
	f := newKeepFixture(t)
	before := f.service(t)
	f.keep(t)
	f.waitRun(t, func(r unsavedRun) bool { return r.Step == "wait" })
	svc := f.service(t)
	if len(svc.Volumes) != 1 || svc.Volumes[0].Name != keepVolume1 || svc.Volumes[0].ContainerPath != keepFolder1 {
		t.Fatalf("volumes = %+v", svc.Volumes)
	}
	if svc.RestartNonce == before.RestartNonce || svc.MaintenanceHold != "" {
		t.Errorf("not restarted or still held: %q %q", svc.RestartNonce, svc.MaintenanceHold)
	}
	if !slices.Equal(f.eng.removed, []string{keepOldID}) {
		t.Error("the old container could be started again without the volume")
	}
	if !bytes.Contains(f.eng.volumes[keepVolume1], []byte("hello")) {
		t.Error("the volume does not hold the file")
	}
	f.eng.mu.Lock()
	f.eng.newName = application.ContainerName("web", application.NameImage(svc), svc.RestartNonce)
	f.eng.mu.Unlock()
	if err := f.db.UpsertConditions(context.Background(), applicationControllerName("web"), []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}); err != nil {
		t.Fatal(err)
	}
	if run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning }); run.State != unsavedDone {
		t.Errorf("run = %+v", run)
	}
}

// Every error before the save leaves the app as it was and removes the unfinished volume.
func TestKeepUnsavedData_ErrorsLeaveTheAppUnchanged(t *testing.T) {
	for name, fault := range map[string]func(*fakeKeepEngine){
		"container read fails": func(e *fakeKeepEngine) { e.failCopy = true },
		"volume write fails":   func(e *fakeKeepEngine) { e.failImport = true },
		"copy differs":         func(e *fakeKeepEngine) { e.corrupt = true },
	} {
		t.Run(name, func(t *testing.T) {
			f := newKeepFixture(t)
			fault(f.eng)
			before := f.service(t)
			f.keep(t)
			run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
			svc := f.service(t)
			if run.State != unsavedFailed || len(svc.Volumes) != 0 || svc.RestartNonce != before.RestartNonce || svc.MaintenanceHold != "" {
				t.Errorf("run = %+v, app = %+v", run, svc)
			}
			f.eng.mu.Lock()
			defer f.eng.mu.Unlock()
			if !f.eng.running || f.eng.starts != 1 || len(f.eng.volumes) != 0 {
				t.Errorf("running = %v, starts = %d, volumes = %v", f.eng.running, f.eng.starts, f.eng.volumes)
			}
		})
	}
}

// Without the hold a new container would replace the old one, so a failed start must keep it.
func TestKeepUnsavedData_FailedStartKeepsTheHold(t *testing.T) {
	f := newKeepFixture(t)
	f.eng.corrupt, f.eng.failStart = true, true
	f.keep(t)
	if run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning }); run.State != unsavedStuck {
		t.Fatalf("run = %+v", run)
	}
	if f.service(t).MaintenanceHold == "" {
		t.Fatal("the hold was released")
	}
	f.eng.mu.Lock()
	f.eng.failStart = false
	f.eng.mu.Unlock()
	f.rt.RecoverKeepFilesHolds(context.Background())
	f.waitRun(t, func(r unsavedRun) bool { return r.State == unsavedFailed })
	if svc := f.service(t); svc.MaintenanceHold != "" || len(svc.Volumes) != 0 || !f.eng.running {
		t.Errorf("not recovered: %+v", svc)
	}
}

func TestKeepUnsavedData_Refusals(t *testing.T) {
	ctx := context.Background()
	cases := map[string]struct {
		setup func(*testing.T, *keepFixture)
		query string
		want  int
		code  string
	}{
		"locked": {setup: func(t *testing.T, f *keepFixture) {
			if err := f.db.SetAppProtection(ctx, "web", "demo", "tester"); err != nil {
				t.Fatal(err)
			}
		}, want: http.StatusLocked, code: "app_locked"},
		"frozen": {setup: func(t *testing.T, f *keepFixture) {
			if err := f.db.SetEmergencyLock(ctx, "tester", "incident", time.Now()); err != nil {
				t.Fatal(err)
			}
		}, want: http.StatusLocked, code: "frozen"},
		"protected environment": {setup: func(t *testing.T, f *keepFixture) {
			now := time.Now().UTC().Format(time.RFC3339)
			if err := errors.Join(
				f.db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: now}),
				f.db.SaveEnvironment(ctx, store.Environment{ID: "prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: now}),
				f.db.SetServiceEnvironment(ctx, "web", "prod"),
			); err != nil {
				t.Fatal(err)
			}
		}, want: http.StatusConflict, code: "protected_environment"},
		"two copies": {setup: func(t *testing.T, f *keepFixture) {
			svc := f.service(t)
			svc.Replicas = 2
			if err := f.db.SaveDesiredService(ctx, svc); err != nil {
				t.Fatal(err)
			}
		}, want: http.StatusConflict, code: "replicas"},
		"no free disk": {setup: func(_ *testing.T, f *keepFixture) {
			f.rt.unsaved.free = func() (int64, error) { return 1 << 20, nil }
		}, want: http.StatusConflict, code: "no_disk_space"},
		"existing volume": {setup: func(_ *testing.T, f *keepFixture) { f.eng.volumes["app-web-taken"] = nil },
			query: "?path=" + url.QueryEscape(keepFolder1) + "&volume=taken", want: http.StatusConflict, code: "volume_exists"},
		"code folder": {query: "?path=/app", want: http.StatusConflict, code: "folder_not_found"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newKeepFixture(t)
			if tc.setup != nil {
				tc.setup(t, f)
			}
			before := f.service(t)
			rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data/plan"+tc.query, "")
			if rec.Code != tc.want || !strings.Contains(rec.Body.String(), `"`+tc.code+`"`) {
				t.Errorf("plan = %d %s", rec.Code, rec.Body.String())
			}
			if tc.query == "" {
				if rec := f.do(t, http.MethodPost, "/api/v1/apps/web/unsaved-data/keep", `{"plan_hash":"x"}`); rec.Code != tc.want {
					t.Errorf("keep = %d %s", rec.Code, rec.Body.String())
				}
			}
			if svc := f.service(t); svc.MaintenanceHold != before.MaintenanceHold || len(svc.Volumes) != 0 || !f.eng.running {
				t.Errorf("a refusal changed the app: %+v", svc)
			}
		})
	}
}

func TestKeepUnsavedData_StalePlan(t *testing.T) {
	f := newKeepFixture(t)
	p := f.plan(t)
	if err := f.db.UpdateServiceVolumes(context.Background(), "web", []store.ServiceVolume{{Name: "app-web-other", ContainerPath: "/other"}}); err != nil {
		t.Fatal(err)
	}
	rec := f.do(t, http.MethodPost, "/api/v1/apps/web/unsaved-data/keep", `{"plan_hash":"`+p.Hash+`"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "plan_changed") {
		t.Errorf("keep = %d %s", rec.Code, rec.Body.String())
	}
}

func TestUnsavedFleet_HidesOtherApps(t *testing.T) {
	t.Parallel()
	f := newKeepFixture(t)
	seedApp(t, f.db, "hidden")
	ctx := context.Background()
	for _, name := range []string{"web", "hidden"} {
		svc, err := f.db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		f.eng.name = unsavedRelease(*svc)
		if s, err := f.rt.unsavedScanOf(ctx, *svc, true); err != nil || s.Status != unsavedFound {
			t.Fatalf("%s: %+v %v", name, s, err)
		}
	}
	f.rt.unsaved.lastPass = time.Now()
	req := authedRequest(t, restrictedFleetUser(t, f.rt, f.db, "app:hidden"), http.MethodGet, "/api/v1/storage/unsaved-data", "")
	rec := httptest.NewRecorder()
	f.rt.Handler().ServeHTTP(rec, req)
	var got unsavedFleetResource
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	if got.Found != 1 || len(got.Items) != 1 || got.Items[0].App != "web" || strings.Contains(rec.Body.String(), keepFolder1) {
		t.Errorf("got %s", rec.Body.String())
	}
	items := f.rt.unsavedDataAttentionItems(req, []string{AbilityRead})
	if len(items) != 1 || items[0].Subject != "web" || slices.ContainsFunc([]string{items[0].Title, items[0].Detail}, func(s string) bool { return strings.Contains(s, keepFolder1) }) {
		t.Errorf("items = %+v", items)
	}
}

func TestUnsavedData_SetAsideIsNotNone(t *testing.T) {
	t.Parallel()
	f := newKeepFixture(t)
	f.eng.changes = []docker.FileChange{{Path: "/etc/app.conf", Kind: docker.FileModified}}
	rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data", "")
	if b := rec.Body.String(); !strings.Contains(b, `"status":"set_aside"`) || !strings.Contains(b, `"aside_files":1`) || !strings.Contains(b, `"aside_in":["/etc"]`) {
		t.Errorf("got %s", b)
	}
}

func (f *keepFixture) holdValue(t *testing.T) string {
	t.Helper()
	v, err := store.KeepFilesHold{
		ContainerID: keepOldID, Container: f.eng.name, Started: f.eng.started,
		Volumes: []store.ServiceVolume{{Name: keepVolume1, ContainerPath: keepFolder1}},
	}.Value()
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// A held container can be the only place the files exist, so nothing may replace it or clean up around it.
func TestKeepUnsavedData_HeldAppRefusesChanges(t *testing.T) {
	f := newKeepFixture(t)
	ctx := context.Background()
	if err := f.db.UpdateServiceMaintenanceHold(ctx, "web", f.holdValue(t)); err != nil {
		t.Fatal(err)
	}
	before := f.service(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"` + before.Image + `"}`},
		{http.MethodPost, "/api/v1/apps/web/restart", ""},
		{http.MethodPost, "/api/v1/apps/web/stop", ""},
		{http.MethodDelete, "/api/v1/apps/web", ""},
	} {
		if rec := f.do(t, c.method, c.path, c.body); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"files_held"`) {
			t.Errorf("%s %s = %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	if svc := f.service(t); svc.Image != before.Image || svc.RestartNonce != before.RestartNonce || svc.Suspended {
		t.Errorf("a refusal changed the app: %+v", svc)
	}
	// Even after a deploy that was already under way.
	if err := f.db.RestartService(ctx, "web"); err != nil {
		t.Fatal(err)
	}
	names, err := f.rt.desiredContainerNames(ctx)
	if err != nil || !slices.Contains(names, f.eng.name) {
		t.Errorf("clean-up may remove the held container: %v %v", names, err)
	}
	if locked, _ := f.rt.volumeLock(keepVolume1); !locked {
		t.Error("clean-up may remove the volume of the copy")
	}
	if locked, _ := f.rt.volumeLock("app-web-other"); locked {
		t.Error("another volume is locked")
	}
}

// When the old container cannot go on, the hold and the volumes stay until a person decides.
func TestKeepUnsavedData_NoWayBackKeepsHoldAndVolumes(t *testing.T) {
	ctx := context.Background()
	cases := map[string]struct {
		during func(*testing.T, *keepFixture)
		giveUp bool
	}{
		"suspended": {during: func(t *testing.T, f *keepFixture) {
			if err := f.db.UpdateServiceSuspended(ctx, "web", true); err != nil {
				t.Error(err)
			}
		}},
		"another release is wanted": {during: func(t *testing.T, f *keepFixture) {
			if err := f.db.RestartService(ctx, "web"); err != nil {
				t.Error(err)
			}
		}, giveUp: true},
		"container gone": {during: func(_ *testing.T, f *keepFixture) {
			f.eng.mu.Lock()
			defer f.eng.mu.Unlock()
			f.eng.gone = true
		}, giveUp: true},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			f := newKeepFixture(t)
			f.eng.corrupt = true
			f.eng.onCopy = func() { tc.during(t, f) }
			f.keep(t)
			run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
			f.eng.mu.Lock()
			_, kept := f.eng.volumes[keepVolume1]
			starts := f.eng.starts
			f.eng.mu.Unlock()
			if run.State != unsavedStuck || f.service(t).MaintenanceHold == "" || !kept || starts != 0 {
				t.Fatalf("run = %+v, volume kept = %v, starts = %d", run, kept, starts)
			}
			var got unsavedDataResource
			if rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data", ""); json.Unmarshal(rec.Body.Bytes(), &got) != nil || (got.GiveUpHash != "") != tc.giveUp {
				t.Fatalf("give up offered = %v: %s", got.GiveUpHash != "", rec.Body.String())
			}
			if !tc.giveUp {
				return
			}
			if !strings.Contains(run.Message, keepVolume1) {
				t.Errorf("the volume with the copy is not named: %s", run.Message)
			}
			keep := "/api/v1/apps/web/unsaved-data/keep"
			if rec := f.do(t, http.MethodPost, keep, `{"give_up":true,"plan_hash":"x"}`); rec.Code != http.StatusConflict || f.service(t).MaintenanceHold == "" {
				t.Fatalf("an unconfirmed choice = %d %s", rec.Code, rec.Body.String())
			}
			if rec := f.do(t, http.MethodPost, keep, `{"give_up":true,"plan_hash":"`+got.GiveUpHash+`"}`); rec.Code != http.StatusOK || f.service(t).MaintenanceHold != "" {
				t.Errorf("the confirmed choice = %d %s", rec.Code, rec.Body.String())
			}
			f.eng.mu.Lock()
			defer f.eng.mu.Unlock()
			if _, kept := f.eng.volumes[keepVolume1]; !kept {
				t.Error("giving up deleted the volume")
			}
		})
	}
}

// The container is removed before anything was copied, so no text may send the user to a volume.
func TestKeepUnsavedData_GoneBeforeTheCopyNamesNoVolume(t *testing.T) {
	f := newKeepFixture(t)
	f.eng.goneOnStop = true
	f.keep(t)
	run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
	if run.State != unsavedStuck || !strings.Contains(run.Message, "is gone") || strings.Contains(run.Message, keepVolume1) {
		t.Fatalf("run = %+v", run)
	}
	var got unsavedDataResource
	if rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data", ""); json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.GiveUpHash == "" {
		t.Fatalf("no way out is offered: %s", rec.Body.String())
	}
	rec := f.do(t, http.MethodPost, "/api/v1/apps/web/unsaved-data/keep", `{"give_up":true,"plan_hash":"`+got.GiveUpHash+`"}`)
	if rec.Code != http.StatusOK || f.service(t).MaintenanceHold != "" {
		t.Fatalf("give up = %d %s", rec.Code, rec.Body.String())
	}
	if run := f.rt.unsavedRunOf("web"); run.State != unsavedGivenUp || strings.Contains(run.Message, keepVolume1) {
		t.Errorf("run = %+v", run)
	}
}

// Another program replaced the container before the run could hold the app: the message must not say its files are still there.
func TestKeepUnsavedData_OldContainerGoneIsSeenWithoutAHold(t *testing.T) {
	f := newKeepFixture(t)
	k := &keepRun{rt: f.rt, runtime: f.eng, app: "web"}
	k.plan.containerID = keepOldID
	for _, gone := range []bool{false, true} {
		f.eng.gone = gone
		if got := k.oldContainerGone(t.Context()); got != gone {
			t.Errorf("gone = %v, want %v", got, gone)
		}
	}
}

// The control plane was killed after it removed the old container and before it ended the hold.
func TestKeepUnsavedData_KilledAfterTheRemoval(t *testing.T) {
	f := newKeepFixture(t)
	ctx := context.Background()
	hold, ok := store.ParseKeepFilesHold(store.DesiredService{MaintenanceHold: f.holdValue(t)})
	if !ok {
		t.Fatal("no hold")
	}
	hold.Copied = true
	value, err := hold.Value()
	if err := errors.Join(err, f.db.UpdateServiceVolumes(ctx, "web", hold.Volumes), f.db.RestartService(ctx, "web"), f.db.UpdateServiceMaintenanceHold(ctx, "web", value)); err != nil {
		t.Fatal(err)
	}
	f.eng.mu.Lock()
	f.eng.running, f.eng.gone, f.eng.volumes[keepVolume1] = false, true, []byte("hello")
	f.eng.mu.Unlock()
	f.rt.RecoverKeepFilesHolds(ctx)
	run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
	svc := f.service(t)
	if run.State != unsavedDone || svc.MaintenanceHold != "" || len(svc.Volumes) != 1 || svc.Volumes[0].Name != keepVolume1 {
		t.Errorf("run = %+v, app = %+v", run, svc)
	}
	f.eng.mu.Lock()
	defer f.eng.mu.Unlock()
	if string(f.eng.volumes[keepVolume1]) != "hello" || f.eng.starts != 0 {
		t.Errorf("volumes = %v, starts = %d", f.eng.volumes, f.eng.starts)
	}
}

// An old container that never starts again must not lock the app for good.
func TestKeepUnsavedData_OldContainerNeverStarts(t *testing.T) {
	f := newKeepFixture(t)
	f.eng.corrupt, f.eng.failStart = true, true
	f.keep(t)
	run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
	if run.State != unsavedStuck || !strings.Contains(run.Message, f.eng.name) || !strings.Contains(run.Message, keepVolume1) {
		t.Fatalf("run = %+v", run)
	}
	var got unsavedDataResource
	if rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data", ""); json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.GiveUpHash == "" {
		t.Fatalf("no way out is offered: %s", rec.Body.String())
	}
	rec := f.do(t, http.MethodPost, "/api/v1/apps/web/unsaved-data/keep", `{"give_up":true,"plan_hash":"`+got.GiveUpHash+`"}`)
	if svc := f.service(t); rec.Code != http.StatusOK || svc.MaintenanceHold != "" || len(svc.Volumes) != 0 {
		t.Errorf("give up = %d %s, app = %+v", rec.Code, rec.Body.String(), svc)
	}
	f.eng.mu.Lock()
	defer f.eng.mu.Unlock()
	if _, kept := f.eng.volumes[keepVolume1]; !kept || len(f.eng.removed) != 0 {
		t.Errorf("volume kept = %v, removed = %v", kept, f.eng.removed)
	}
}

// Without its record, a held app still reads as stopped and can be finished.
func TestKeepUnsavedData_RemovalFailureKeepsTheHold(t *testing.T) {
	f := newKeepFixture(t)
	f.eng.failRemove = true
	f.keep(t)
	run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
	if svc := f.service(t); run.State != unsavedStuck || svc.MaintenanceHold == "" || len(svc.Volumes) != 1 {
		t.Fatalf("run = %+v, app = %+v", run, svc)
	}
	f.rt.unsaved.mu.Lock()
	f.rt.unsaved.runs = nil
	f.rt.unsaved.mu.Unlock()
	if rec := f.do(t, http.MethodGet, "/api/v1/apps/web/unsaved-data", ""); !strings.Contains(rec.Body.String(), `"state":"stopped"`) {
		t.Errorf("no way out is offered: %s", rec.Body.String())
	}
	f.eng.mu.Lock()
	f.eng.failRemove = false
	f.eng.mu.Unlock()
	if rec := f.do(t, http.MethodPost, "/api/v1/apps/web/unsaved-data/keep", `{}`); rec.Code != http.StatusAccepted {
		t.Fatalf("retry = %d %s", rec.Code, rec.Body.String())
	}
	run = f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
	if svc := f.service(t); run.State != unsavedDone || svc.MaintenanceHold != "" || len(svc.Volumes) != 1 || len(f.eng.removed) != 1 {
		t.Errorf("run = %+v, app = %+v, removed = %v", run, svc, f.eng.removed)
	}
}

// The restart makes saved changes live, so only those the user saw may be waiting.
func TestKeepUnsavedData_SettingChangedDuringTheCopy(t *testing.T) {
	f := newKeepFixture(t)
	before := f.service(t)
	change := func() {
		svc := f.service(t)
		svc.Env = map[string]string{"NEW": "value"}
		if err := f.db.SaveDesiredService(context.Background(), svc); err != nil {
			t.Error(err)
		}
	}
	f.eng.onCopy = change
	f.keep(t)
	run := f.waitRun(t, func(r unsavedRun) bool { return r.State != unsavedRunning })
	svc := f.service(t)
	if run.State != unsavedFailed || len(svc.Volumes) != 0 || svc.MaintenanceHold != "" || svc.RestartNonce != before.RestartNonce || !f.eng.running {
		t.Errorf("run = %+v, app = %+v", run, svc)
	}
}
