package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/fixit"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

// fakeLogHost stands in for Docker plus the reconciler: a restarted app gets a
// bounded container and the applied record on the next listing.
type fakeLogHost struct {
	db    *store.DB
	list  map[string]docker.ContainerState
	limit map[string]bool
	anon  map[string]bool
	fail  map[string]bool
	// onRestart runs when a restarted app is first listed.
	onRestart func()
}

func (*fakeLogHost) Ping(context.Context) error { return nil }

func (f *fakeLogHost) ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	if name := strings.TrimSuffix(prefix, "-"); prefix != "" {
		svc, err := f.db.GetDesiredService(ctx, name)
		if err != nil {
			return nil, err
		}
		if svc.RestartNonce == "" {
			return f.all(), nil
		}
		if f.onRestart != nil {
			f.onRestart()
		}
		n := application.ContainerName(name, application.NameImage(*svc), svc.RestartNonce)
		f.list[n] = docker.ContainerState{ID: n, Name: n, Running: true}
		f.limit[n] = true
		for old := range f.list {
			if strings.HasPrefix(old, prefix) && old != n {
				delete(f.list, old)
			}
		}
		if err := f.db.SaveAppliedConfig(ctx, store.AppliedConfig{ServiceName: name, Release: n}); err != nil {
			return nil, err
		}
	}
	return f.all(), nil
}

func (f *fakeLogHost) all() []docker.ContainerState {
	var out []docker.ContainerState
	for _, c := range f.list {
		out = append(out, c)
	}
	return out
}

func (f *fakeLogHost) InspectLogRotation(_ context.Context, id string) (docker.LogRotationInfo, error) {
	if f.fail[id] {
		return docker.LogRotationInfo{}, errors.New("inspect failed")
	}
	info := docker.LogRotationInfo{Driver: "json-file", AnonymousVolume: f.anon[id]}
	if f.limit[id] {
		info.MaxSize, info.MaxFile = "10m", 3
	}
	return info, nil
}

func TestLogLimitFixRestartsOnlyUnboundedApps(t *testing.T) {
	ctx := context.Background()
	rt, db := newFixitRouter(t)
	cookie := loginTestSession(t, rt, db)
	host := &fakeLogHost{db: db, list: map[string]docker.ContainerState{}, limit: map[string]bool{}}
	rt.dockerPinger = host
	add := func(name string, bounded bool) {
		n := name
		host.list[n] = docker.ContainerState{ID: n, Name: n, Running: true}
		host.limit[n] = bounded
	}
	appName := func(name string) string {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1"}); err != nil {
			t.Fatal(err)
		}
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		return application.ContainerName(name, application.NameImage(*svc), svc.RestartNonce)
	}
	web, ok, locked := appName("web"), appName("ok"), appName("locked")
	add(web, false)
	add(ok, true)
	add(locked, false)
	add(database.ContainerName("pg"), false)
	add("someone-elses", false)
	if err := db.SetAppProtection(ctx, "locked", "keep", "root"); err != nil {
		t.Fatal(err)
	}

	apply := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/docker.logs.limit/apply", body))
		return rec
	}
	plan, err := rt.logLimitPlan(ctx)
	if err != nil || len(plan.Apps) != 2 || len(plan.Left) != 2 {
		t.Fatalf("plan: %+v %v", plan, err)
	}
	if rec := apply(`{"params":{"rotation.stale":"10:3"}}`); rec.Code != http.StatusConflict {
		t.Fatalf("stale plan: %d %s", rec.Code, rec.Body)
	}
	if rec := apply(`{"params":{"` + plan.ParamName() + `":"999999:3"}}`); rec.Code != http.StatusBadRequest {
		t.Fatalf("out of range: %d %s", rec.Code, rec.Body)
	}
	if size, files := rt.runtimeSettings.ContainerLogRotation(ctx); size != 0 || files != 0 {
		t.Fatalf("refused applies changed settings: %d %d", size, files)
	}

	rec := apply(`{"params":{"` + plan.ParamName() + `":"10:3"}}`)
	var res fixit.Result
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil || res.Outcome != fixit.OutcomeFixed {
		t.Fatalf("apply: %d %s", rec.Code, rec.Body)
	}
	for name, want := range map[string]bool{"web": true, "ok": false, "locked": false} {
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil || (svc.RestartNonce != "") != want {
			t.Errorf("%s restarted = %v, want %v (%v)", name, svc.RestartNonce != "", want, err)
		}
	}
	after, err := rt.logLimitPlan(ctx)
	if err != nil || after.Failing() {
		t.Fatalf("second run must find nothing: %+v %v", after, err)
	}
}

func TestLogLimitFixBlocksAndSurvivesDisconnect(t *testing.T) {
	ctx := context.Background()
	rt, db := newFixitRouter(t)
	cookie := loginTestSession(t, rt, db)
	host := &fakeLogHost{db: db, list: map[string]docker.ContainerState{}, limit: map[string]bool{}, anon: map[string]bool{}, fail: map[string]bool{}}
	rt.dockerPinger = host
	names := map[string]string{}
	for _, name := range []string{"anon", "broken", "dirty", "one", "two"} {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx:1"}); err != nil {
			t.Fatal(err)
		}
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil {
			t.Fatal(err)
		}
		n := application.ContainerName(name, application.NameImage(*svc), "")
		names[name] = n
		host.list[n] = docker.ContainerState{ID: n, Name: n, Running: true}
	}
	host.anon[names["anon"]] = true
	host.fail[names["broken"]] = true
	if _, err := db.ExecContext(ctx, `UPDATE desired_services SET env_dirty = 1 WHERE name = 'dirty'`); err != nil {
		t.Fatal(err)
	}

	plan, err := rt.logLimitPlan(ctx)
	if err != nil {
		t.Fatal(err)
	}
	blocked := map[string]string{}
	for _, a := range plan.Apps {
		blocked[a.Name] = a.Blocked
	}
	// "broken" cannot be inspected, so the scan never lists it as restartable.
	if blocked["anon"] != "copy the data out, then attach a volume" || blocked["dirty"] == "" || blocked["one"] != "" || blocked["two"] != "" {
		t.Fatalf("blocked: %v", blocked)
	}
	if svc, err := db.GetDesiredService(ctx, "broken"); err != nil {
		t.Fatal(err)
	} else if reason, err := rt.logLimitBlocked(ctx, *svc); err != nil || reason == "" {
		t.Fatalf("inspect error must block: %q %v", reason, err)
	}

	body := `{"params":{"` + plan.ParamName() + `":"10:3"}}`
	rt.fixit.logLimit.Lock()
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/docker.logs.limit/apply", body))
	rt.fixit.logLimit.Unlock()
	if rec.Code != http.StatusConflict {
		t.Fatalf("second apply: %d %s", rec.Code, rec.Body)
	}

	reqCtx, disconnect := context.WithCancel(ctx)
	host.onRestart = disconnect
	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/fixes/docker.logs.limit/apply", body).WithContext(reqCtx))
	for name, want := range map[string]bool{"anon": false, "broken": false, "dirty": false, "one": true, "two": true} {
		svc, err := db.GetDesiredService(ctx, name)
		if err != nil || (svc.RestartNonce != "") != want {
			t.Errorf("%s restarted = %v, want %v (%v) %s", name, svc.RestartNonce != "", want, err, rec.Body)
		}
	}
	attempts, err := db.RecentFixitAttempts(ctx, fixit.LogLimitFixID, "docker", 1)
	if err != nil || len(attempts) != 1 || attempts[0].Outcome != string(fixit.OutcomeFixed) {
		t.Fatalf("attempt: %+v %v", attempts, err)
	}
	// Capped already: a restart request leaves it alone.
	before, _ := db.GetDesiredService(ctx, "one")
	if err := rt.restartForLogLimit(ctx, "one", "root"); err != nil {
		t.Fatal(err)
	}
	if after, _ := db.GetDesiredService(ctx, "one"); after.RestartNonce != before.RestartNonce {
		t.Fatal("a capped app was restarted again")
	}
}

func TestLogLimitFixBlocksPendingChangesAndNoContainers(t *testing.T) {
	ctx := context.Background()
	rt, db := newFixitRouter(t)
	host := &fakeLogHost{db: db, list: map[string]docker.ContainerState{}}
	rt.dockerPinger = host
	blocked := func(svc store.DesiredService, applied *store.AppliedConfig, running bool) string {
		t.Helper()
		if err := db.SaveDesiredService(ctx, svc); err != nil {
			t.Fatal(err)
		}
		if applied != nil {
			if err := db.SaveAppliedConfig(ctx, *applied); err != nil {
				t.Fatal(err)
			}
		}
		got, err := db.GetDesiredService(ctx, svc.Name)
		if err != nil {
			t.Fatal(err)
		}
		host.list = map[string]docker.ContainerState{}
		if running {
			n := application.ContainerName(svc.Name, application.NameImage(*got), "")
			host.list[n] = docker.ContainerState{ID: n, Name: n, Running: true}
		}
		reason, err := rt.logLimitBlocked(ctx, *got)
		if err != nil {
			t.Fatal(err)
		}
		return reason
	}
	secret := blocked(store.DesiredService{Name: "secret", Image: "nginx:1"}, &store.AppliedConfig{
		ServiceName: "secret", EnvHashes: map[string]string{"TOKEN": "old"},
		Fields: map[string]string{store.AppliedFieldSecretKeys: "TOKEN"},
	}, true)
	volume := blocked(store.DesiredService{Name: "volume", Image: "nginx:1", Volumes: []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}},
		&store.AppliedConfig{ServiceName: "volume", Fields: map[string]string{store.AppliedFieldVolumes: "old"}}, true)
	for name, reason := range map[string]string{"secret": secret, "volume": volume} {
		if !strings.Contains(reason, "pending changes") {
			t.Errorf("%s: %q", name, reason)
		}
	}
	if reason := blocked(store.DesiredService{Name: "gone", Image: "nginx:1"}, nil, false); !strings.Contains(reason, "no running container") {
		t.Errorf("empty list: %q", reason)
	}
	if reason := blocked(store.DesiredService{Name: "clean", Image: "nginx:1"}, nil, true); reason != "" {
		t.Errorf("clean app blocked: %q", reason)
	}
}
