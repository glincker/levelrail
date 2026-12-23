package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/store"
)

type restartRuntime struct {
	*fakeExecAppRuntime
	removed        []string
	removedVolumes []string
}

// Only the database container exists, no pooler.
func (f *restartRuntime) InspectByName(_ context.Context, name string) (*docker.ContainerState, error) {
	if strings.HasSuffix(name, "-pooler") {
		return nil, nil
	}
	return &docker.ContainerState{ID: "old", Running: true}, nil
}

func (f *restartRuntime) Stop(context.Context, string, time.Duration) error { return nil }

func (f *restartRuntime) Remove(_ context.Context, id string, _ bool) error {
	f.removed = append(f.removed, id)
	return nil
}

func (f *restartRuntime) RemoveVolume(_ context.Context, name string) error {
	f.removedVolumes = append(f.removedVolumes, name)
	return nil
}

func TestHandleRestartDatabase(t *testing.T) {
	fake := &restartRuntime{fakeExecAppRuntime: &fakeExecAppRuntime{}}
	db := openTestDB(t)
	secrets := &fakeSecretSetter{}
	rt := NewRouter(discardLogger(), testBrand(), db, WithSecretSetter(secrets), WithExecRuntime(func(string) (docker.Runtime, error) { return fake, nil }))
	cookie := loginTestSession(t, rt, db)
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "main", Engine: store.EnginePostgres, Version: "16"}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	restart := func() int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/restart", ""))
		return rec.Code
	}

	if code := restart(); code != http.StatusConflict || len(fake.removed) != 0 {
		t.Fatalf("unreadable password: status = %d, removed = %v, want 409 and nothing removed", code, fake.removed)
	}
	secrets.resolveValues = map[string]string{"main/" + database.PostgresPasswordEnvKey: "test-value"}
	clearBusy, _ := backup.TryMarkImport(backup.DatabaseBusyKey("main"))
	stop := httptest.NewRecorder()
	rt.Handler().ServeHTTP(stop, authedRequest(t, cookie, http.MethodPost, "/api/v1/databases/main/stop", ""))
	if code := restart(); code != http.StatusConflict || stop.Code != http.StatusConflict || len(fake.removed) != 0 {
		t.Fatalf("busy: restart = %d, stop = %d, removed = %v, want 409 and nothing removed", code, stop.Code, fake.removed)
	}
	clearBusy()

	if code := restart(); code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if len(fake.removed) != 1 || fake.removed[0] != "old" || len(fake.removedVolumes) != 0 {
		t.Fatalf("removed = %v, volumes = %v, want only the old container", fake.removed, fake.removedVolumes)
	}
	conds, err := db.GetConditions(ctx, databaseControllerName("main"))
	if err != nil || len(conds) != 1 || conds[0].Reason != "Restarting" {
		t.Fatalf("conditions = %+v, err = %v, want Restarting", conds, err)
	}

	if err := db.UpdateDatabaseSuspended(ctx, "main", true); err != nil {
		t.Fatalf("suspend: %v", err)
	}
	if code := restart(); code != http.StatusConflict || len(fake.removed) != 1 {
		t.Fatalf("status = %d, removed = %v, want 409 and nothing removed", code, fake.removed)
	}
}
