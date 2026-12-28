package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func bindMountApp(t *testing.T, db *store.DB, abilities []string) string {
	t.Helper()
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{
		Name: "web", Image: "levelrail/web:1", Port: 3000,
		BindMounts: []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/host"}},
	}); err != nil {
		t.Fatalf("seed web: %v", err)
	}
	const token = "bind-mount-token"
	if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bm", Name: "bm", TokenHash: hashToken(token), Abilities: abilities}); err != nil {
		t.Fatalf("save token: %v", err)
	}
	return token
}

func TestBindMountApp_RunChangeNeedsRoot(t *testing.T) {
	for name, tc := range map[string]struct{ method, path, body string }{
		"update image":   {http.MethodPut, "/api/v1/apps/web", `{"image":"levelrail/web:2","port":3000}`},
		"update command": {http.MethodPut, "/api/v1/apps/web", `{"command":["sh"]}`},
		"deploy image":   {http.MethodPost, "/api/v1/apps/web/deploys", `{"image":"levelrail/web:2"}`},
		"canary image":   {http.MethodPost, "/api/v1/apps/web/canary", `{"image":"levelrail/web:2"}`},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			token := bindMountApp(t, db, []string{AbilityRead, AbilityWrite, AbilityDeploy})

			rec := serve(rt, bearerRequest(tc.method, tc.path, tc.body, token))
			if rec.Code != http.StatusForbidden {
				t.Fatalf("status = %d, want 403, body = %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetDesiredService(context.Background(), "web")
			if err != nil || got.Image != "levelrail/web:1" || len(got.Command) != 0 {
				t.Errorf("app = %+v, err = %v, want it unchanged", got, err)
			}
		})
	}
}

func TestAppClone_BindMountsNeedRoot(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		want      int
	}{
		"write": {[]string{AbilityRead, AbilityWrite}, 0},
		"root":  {[]string{AbilityRoot}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			token := bindMountApp(t, db, tc.abilities)

			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/apps/web/clone", `{"new_name":"copy"}`, token))
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetDesiredService(context.Background(), "copy")
			if err != nil {
				t.Fatalf("load clone: %v", err)
			}
			if len(got.BindMounts) != tc.want {
				t.Errorf("BindMounts = %v, want %d", got.BindMounts, tc.want)
			}
		})
	}
}

func TestEnvironmentClone_BindMountsNeedRoot(t *testing.T) {
	for name, tc := range map[string]struct {
		abilities []string
		want      int
	}{
		"deploy": {[]string{AbilityRead, AbilityDeploy}, 0},
		"root":   {[]string{AbilityRoot}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			rt, db := newTestRouter(t)
			seedCloneFixture(t, db)
			ctx := context.Background()
			web, err := db.GetDesiredService(ctx, "web")
			if err != nil {
				t.Fatalf("load web: %v", err)
			}
			web.BindMounts = []store.ServiceBindMount{{HostPath: "/srv/data", ContainerPath: "/host"}}
			if err := db.SaveDesiredService(ctx, *web); err != nil {
				t.Fatalf("save web: %v", err)
			}
			const raw = "bind-mount-clone"
			if err := db.SaveAPIToken(ctx, store.APIToken{ID: "bm", Name: "bm", TokenHash: hashToken(raw), Abilities: tc.abilities}); err != nil {
				t.Fatalf("save token: %v", err)
			}

			rec := serve(rt, bearerRequest(http.MethodPost, "/api/v1/environments/env_src/clone", `{"new_environment_name":"copy"}`, raw))
			if rec.Code != http.StatusCreated {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			got, err := db.GetDesiredService(ctx, "web-copy")
			if err != nil {
				t.Fatalf("load clone: %v", err)
			}
			if len(got.BindMounts) != tc.want {
				t.Errorf("BindMounts = %v, want %d", got.BindMounts, tc.want)
			}
		})
	}
}
