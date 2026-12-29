package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type lockdownDiffer struct {
	fakeDiffLister
	paths []string
}

func (d lockdownDiffer) ContainerFileChanges(context.Context, string) ([]docker.FileChange, error) {
	out := make([]docker.FileChange, 0, len(d.paths))
	for _, p := range d.paths {
		out = append(out, docker.FileChange{Path: p, Kind: docker.FileAdded})
	}
	return out, nil
}

func lockdownHarness(t *testing.T, age time.Duration, paths ...string) (*store.DB, func(body string) *httptest.ResponseRecorder) {
	t.Helper()
	db, _, post := lockdownRouter(t, age, paths...)
	return db, post
}

func lockdownRouter(t *testing.T, age time.Duration, paths ...string) (*store.DB, *Router, func(body string) *httptest.ResponseRecorder) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db)
	name := seedContainersApp(t, db, "")
	rt.containers = lockdownDiffer{fakeDiffLister{&fakeExecAppRuntime{listByPrefixResult: []docker.ContainerState{
		{ID: "0123456789abcdef0123", Name: name, Running: true, Created: time.Now().Add(-age)},
	}}}, paths}
	cookie := loginTestSession(t, rt, db)
	return db, rt, func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/lockdown", body))
		return rec
	}
}

func TestAppLockdown_ApplyAndUndo(t *testing.T) {
	t.Parallel()
	db, post := lockdownHarness(t, 10000*time.Hour, "/run/app.pid")
	rec := post(`{"tmpfs":["/run"],"volumes":[]}`)
	var got lockdownResult
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Previous == nil {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatal(err)
	}
	if svc.Resources.ReadOnlyRootfs == nil || !*svc.Resources.ReadOnlyRootfs || svc.Resources.MemoryBytes != 1<<29 {
		t.Errorf("resources = %+v", svc.Resources)
	}
	if svc.Runtime == nil || len(svc.Runtime.Tmpfs) != 1 || !strings.HasPrefix(svc.Runtime.Tmpfs[0], "/run:size=") {
		t.Errorf("runtime = %+v", svc.Runtime)
	}

	undo, err := json.Marshal(lockdownRequest{Undo: got.Previous})
	if err != nil {
		t.Fatal(err)
	}
	if rec = post(string(undo)); rec.Code != http.StatusOK {
		t.Fatalf("undo status = %d body = %s", rec.Code, rec.Body.String())
	}
	if svc, err = db.GetDesiredService(context.Background(), "web"); err != nil {
		t.Fatal(err)
	}
	if svc.Resources.ReadOnlyRootfs != nil || svc.Runtime != nil {
		t.Errorf("after undo resources = %+v runtime = %+v", svc.Resources, svc.Runtime)
	}
	if rec = post(string(undo)); rec.Code != http.StatusPreconditionFailed {
		t.Errorf("second undo status = %d", rec.Code)
	}
}

func TestAppLockdown_Refusals(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		age   time.Duration
		paths []string
		body  string
		code  int
		want  string
	}{
		{"unavailable", time.Second, nil, `{}`, http.StatusConflict, codeLockdownUnavailable},
		{"blocked", 10000 * time.Hour, []string{"/usr/lib/x"}, `{}`, http.StatusConflict, codeLockdownBlocked},
		{"changed", 10000 * time.Hour, []string{"/run/a"}, `{"tmpfs":[]}`, http.StatusPreconditionFailed, codeLockdownChanged},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			db, post := lockdownHarness(t, tc.age, tc.paths...)
			rec := post(tc.body)
			if rec.Code != tc.code || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
			}
			svc, err := db.GetDesiredService(context.Background(), "web")
			if err != nil || svc.Resources.ReadOnlyRootfs != nil || svc.Runtime != nil {
				t.Errorf("refusal changed the app: %v %+v", err, svc)
			}
		})
	}
}

type staleSaveStore struct{ AppStore }

func (staleSaveStore) SaveDesiredService(context.Context, store.DesiredService) error {
	return store.ErrStaleDesiredService
}

func TestAppLockdown_StaleSaveIsNotRetried(t *testing.T) {
	t.Parallel()
	_, rt, post := lockdownRouter(t, 10000*time.Hour, "/run/app.pid")
	rt.apps = staleSaveStore{rt.apps}
	rec := post(`{"tmpfs":["/run"],"volumes":[]}`)
	if rec.Code != http.StatusPreconditionFailed || !strings.Contains(rec.Body.String(), codeLockdownChanged) {
		t.Fatalf("status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestSetLockdownRestoresRuntimeReadOnly(t *testing.T) {
	t.Parallel()
	off, on := false, true
	before := store.DesiredService{Runtime: &spec.RuntimeOptions{ReadOnly: &off}}
	applied := setLockdown(before, &on, &on, nil)
	undone := setLockdown(applied, nil, &off, nil)
	if !*applied.Runtime.ReadOnly || undone.Runtime == nil || *undone.Runtime.ReadOnly {
		t.Errorf("applied = %+v, undone = %+v", applied.Runtime, undone.Runtime)
	}
}

// A path already mounted keeps its own options.
func TestWithSuggestedTmpfsKeepsExisting(t *testing.T) {
	t.Parallel()
	got := withSuggestedTmpfs([]string{"/run:size=1m"}, []string{"/run", "/var/log"})
	if len(got) != 2 || got[0] != "/run:size=1m" || !slices.ContainsFunc(got, func(e string) bool { return strings.HasPrefix(e, "/var/log:size=") }) {
		t.Errorf("tmpfs = %v", got)
	}
}
