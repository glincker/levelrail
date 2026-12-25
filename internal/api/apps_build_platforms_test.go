package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func TestAppBuildPlatformsNeedTheRegistry(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedWebAppForTest(t, db)
	ctx := context.Background()
	const path, both = "/api/v1/apps/web/build-settings", `{"platforms":["linux/arm64","linux/amd64"]}`

	expectBlocked := func(want string) {
		t.Helper()
		var out appBuildSettingsResource
		rec := ctxDo(t, rt, http.MethodGet, path, "", cookie)
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil || out.PlatformsBlocked != want || out.Platforms == nil {
			t.Fatalf("blocked = %q, platforms = %v, err = %v, want %q", out.PlatformsBlocked, out.Platforms, err, want)
		}
		code := http.StatusConflict
		if want == "" {
			code = http.StatusOK
		}
		if rec := ctxDo(t, rt, http.MethodPut, path, both, cookie); rec.Code != code {
			t.Fatalf("PUT while %q = %d, want %d (%s)", want, rec.Code, code, rec.Body.String())
		}
	}

	expectBlocked(platformsRegistryOff)
	if err := db.UpdateRegistrySettings(ctx, store.RegistrySettings{Enabled: true, Host: "reg.example.com"}); err != nil {
		t.Fatal(err)
	}
	expectBlocked(platformsTransferOff)
	if err := db.SetRuntimeSetting(ctx, runtimesettings.KeyBuildTransferMode, "registry", "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	rt.runtimeSettings = runtimesettings.New(db, func(string) (string, bool) { return "", false })
	expectBlocked(platformsRegistryKey)
	rt.registryToken = &build.RegistryTokenService{}
	expectBlocked(platformsRegistryStarting)
	rt.registryTokenActive = func() bool { return true }

	if rec := ctxDo(t, rt, http.MethodPut, path, `{"platforms":["linux/amd64"]}`, cookie); rec.Code != http.StatusBadRequest {
		t.Fatalf("one platform = %d, want 400", rec.Code)
	}
	expectBlocked("")

	var req deploy.Request
	rt.applyAppBuildSettings(ctx, "web", &req)
	if len(req.Platforms) != 2 {
		t.Fatalf("deploy platforms = %v", req.Platforms)
	}
	snap := rt.snapshotBuildSettings(ctx, "web")

	rt.registryTokenActive = func() bool { return false }
	if rec := ctxDo(t, rt, http.MethodPut, path, `{"target":"runtime"}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("another setting while the registry is away = %d", rec.Code)
	}
	if rec := ctxDo(t, rt, http.MethodPut, path, `{"platforms":[]}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("turning it off while the registry is away = %d", rec.Code)
	}
	var live, held deploy.Request
	rt.applyAppBuildSettings(ctx, "web", &live)
	rt.applyAppBuildSettings(replayContext(ctx, deploy.HeldRequest{BuildSettings: snap}), "web", &held)
	if len(live.Platforms) != 0 || len(held.Platforms) != 2 {
		t.Fatalf("live = %v, held = %v", live.Platforms, held.Platforms)
	}
}
