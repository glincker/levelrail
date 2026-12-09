package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestDatabaseTLSToggle_AcceptsRedisFamilyAndDragonfly(t *testing.T) {
	rt, db, _ := newAccessTestRouter(t)
	setter := &fakeSecretSetter{}
	rt.secrets = setter
	ctx := context.Background()
	for _, d := range []store.DesiredDatabase{
		{Name: "cache", Engine: store.EngineValkey, Version: "8"},
		{Name: "kv", Engine: store.EngineKeyDB, Version: "latest"},
		{Name: "df", Engine: store.EngineDragonfly, Version: "latest"},
	} {
		if err := db.SaveDesiredDatabase(ctx, d); err != nil {
			t.Fatalf("seed %s: %v", d.Name, err)
		}
	}
	cookie := loginTestSession(t, rt, db)

	rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/cache/tls", `{"enabled":true}`)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"mode":"on"`) {
		t.Fatalf("valkey toggle = %d %s, want 200 mode on", rec.Code, rec.Body.String())
	}
	if mode, _ := db.GetDatabaseTLSMode(ctx, "cache"); mode != store.DatabaseTLSModeOn {
		t.Errorf("stored mode = %q, want on", mode)
	}

	rec = viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/kv/tls", `{"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Errorf("keydb toggle = %d, want 200", rec.Code)
	}

	rec = viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/df/tls", `{"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("dragonfly toggle = %d %s, want 200", rec.Code, rec.Body.String())
	}
	if setter.lastService != "df" || setter.lastKey != "redis_password" || len(setter.lastValue) < 32 {
		t.Errorf("dragonfly password not stored: %+v", setter.lastKey)
	}
	if strings.Contains(rec.Body.String(), setter.lastValue) {
		t.Error("generated password leaked in the response")
	}
	rec = viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/df/tls", `{"mode":"optional"}`)
	if rec.Code != http.StatusBadRequest {
		t.Errorf("dragonfly optional = %d, want 400", rec.Code)
	}
}

func TestDatabaseTLSToggle_DragonflyKeepsExistingPassword(t *testing.T) {
	rt, db, _ := newAccessTestRouter(t)
	setter := &fakeSecretSetter{existsValues: map[string]bool{"df/redis_password": true}}
	rt.secrets = setter
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "df", Engine: store.EngineDragonfly, Version: "latest"}); err != nil {
		t.Fatal(err)
	}
	cookie := loginTestSession(t, rt, db)
	rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/df/tls", `{"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle = %d %s", rec.Code, rec.Body.String())
	}
	if setter.calls != 0 {
		t.Errorf("existing password was overwritten (%d writes)", setter.calls)
	}
}

func TestDatabaseTLSToggle_FlagsLinkedApps(t *testing.T) {
	rt, db, _ := newAccessTestRouter(t)
	rt.secrets = &fakeSecretSetter{existsValues: map[string]bool{"df/redis_password": true}}
	ctx := context.Background()
	if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "df", Engine: store.EngineDragonfly, Version: "latest"}); err != nil {
		t.Fatal(err)
	}
	linked := store.DesiredService{Name: "linked", Image: "levelrail/web:1", Port: 3000, DatabaseEnv: map[string]store.DatabaseEnvRef{"REDIS_URL": {Database: "df", Field: "url"}}}
	other := store.DesiredService{Name: "other", Image: "levelrail/web:1", Port: 3000}
	for _, s := range []store.DesiredService{linked, other} {
		if err := db.SaveDesiredService(ctx, s); err != nil {
			t.Fatal(err)
		}
	}
	cookie := loginTestSession(t, rt, db)
	rec := viewerDo(t, rt, cookie, http.MethodPut, "/api/v1/databases/df/tls", `{"enabled":true}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("toggle = %d %s", rec.Code, rec.Body.String())
	}
	if got, _ := db.GetDesiredService(ctx, "linked"); !got.EnvDirty {
		t.Error("linked app not flagged env_dirty after the TLS switch")
	}
	if got, _ := db.GetDesiredService(ctx, "other"); got.EnvDirty {
		t.Error("unlinked app flagged")
	}
}

func TestCopyDatabaseTLSMode_DragonflyCloneGetsPassword(t *testing.T) {
	rt, db, _ := newAccessTestRouter(t)
	setter := &fakeSecretSetter{}
	rt.secrets = setter
	ctx := context.Background()
	for _, n := range []string{"df", "df2"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: n, Engine: store.EngineDragonfly, Version: "latest"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SetDatabaseTLSMode(ctx, "df", store.DatabaseTLSModeOn); err != nil {
		t.Fatal(err)
	}
	rt.copyDatabaseTLSMode(ctx, "df", "df2")
	if setter.lastService != "df2" || setter.lastKey != "redis_password" || len(setter.lastValue) < 32 {
		t.Errorf("clone password not stored: service=%q key=%q", setter.lastService, setter.lastKey)
	}
}
