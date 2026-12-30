package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/secretconn"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/unused"
)

func TestUnusedReport_ScopedAndNoSecretValues(t *testing.T) {
	f := newTeamFixture(t)
	ctx := context.Background()
	for _, app := range []string{appA, appB} {
		svc, err := f.db.GetDesiredService(ctx, app)
		if err != nil {
			t.Fatal(err)
		}
		svc.Replicas = 0
		if err := f.db.SaveDesiredService(ctx, *svc); err != nil {
			t.Fatal(err)
		}
		id, err := store.NewDeployAttemptID()
		if err != nil {
			t.Fatal(err)
		}
		if err := f.db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: id, ServiceName: app, Image: "nginx:2",
			Status: store.DeployAttemptStatusRefused, StartedAt: time.Now().Add(-90 * 24 * time.Hour)}); err != nil {
			t.Fatal(err)
		}
	}
	plain := "unused-report-tok"
	if err := f.db.SaveAPIToken(ctx, store.APIToken{ID: "tok-unused", Name: "u", TokenHash: hashToken(plain), Abilities: []string{AbilityRead}, OwnerUserID: f.members[store.TeamRoleOwner].ID}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.SetAPITokenScope(ctx, store.APITokenScope{TokenID: "tok-unused", TeamID: teamA, ProjectID: projA, Role: store.TeamRoleOwner}); err != nil {
		t.Fatal(err)
	}
	rec := bindingsDo(t, f.rt, http.MethodGet, "/api/v1/unused-report", plain, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("team scoped caller = %d, want 403 (instance wide report): %s", rec.Code, rec.Body.String())
	}
}

func TestUnusedReport_AdminSeesStoppedAppAndNoValues(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "idle-app", Image: "img:v1", Port: 3000, Replicas: 0, Env: map[string]string{"K": "plain-env-value"}}); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-90 * 24 * time.Hour)
	if err := db.SetAppSleepIdle(ctx, "idle-app", 10, old); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "idle-app", true, old); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/unused-report", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("unused report = %d: %s", rec.Code, rec.Body.String())
	}
	var got unusedReportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 1 || got.Apps[0].Name != "idle-app" {
		t.Fatalf("apps = %+v", got.Apps)
	}
	if strings.Contains(rec.Body.String(), "plain-env-value") {
		t.Fatal("an env value leaked into the report")
	}
}

func TestUnusedReport_SkipsInternalSecretsAndCountsSuspended(t *testing.T) {
	rt, db := newTestRouter(t)
	ctx := context.Background()
	cookie := loginTestSession(t, rt, db)
	old := time.Now().Add(-90 * 24 * time.Hour)
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "stopped-app", Image: "img:v1", Port: 3000, Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceSuspended(ctx, "stopped-app", true); err != nil {
		t.Fatal(err)
	}
	if err := db.AddAppEvent(ctx, store.AppEvent{AppName: "stopped-app", Kind: store.AppEventSuspend, Title: "Stopped", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "running-app", Image: "img:v1", Port: 3000, Replicas: 1}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/unused-report", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("unused report = %d: %s", rec.Code, rec.Body.String())
	}
	var got unusedReportResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Apps) != 1 || got.Apps[0].Name != "stopped-app" || got.Apps[0].IdleDays < 89 {
		t.Fatalf("apps = %+v", got.Apps)
	}
}

func TestUnusedApps_LegacyVaultRefCountsAsVaultConnection(t *testing.T) {
	rt, _ := newTestRouter(t)
	apps := rt.unusedApps(context.Background(), []store.DesiredService{
		{Name: "legacy", Image: "img:v1", Replicas: 1, VaultEnv: map[string]store.VaultEnvRef{"TOKEN": {Path: "kv/a", Key: "k"}}},
	})
	if len(apps) != 1 || len(apps[0].SecretConns) != 1 || apps[0].SecretConns[0] != secretconn.LegacyVaultName {
		t.Fatalf("secret conns = %+v", apps)
	}
	if got := unused.FindSecrets([]string{secretconn.LegacyVaultName}, nil, apps); len(got) != 0 {
		t.Fatalf("vault listed as unused: %+v", got)
	}
}

func TestUnusedReport_LiveDatabaseSecretsAreNotOrphaned(t *testing.T) {
	rt, db, m, cookie := newDatabaseSecretsRouter(t)
	WithStaleSecretCounter(db)(rt)
	ctx := context.Background()
	for _, k := range [][2]string{{"orders", "tls_cert"}, {"orders", "tls_key"}, {"preview-db-isolation:p1:K", "password"}, {"gone-app", "API_KEY"}} {
		if err := m.SetValue(ctx, k[0], k[1], "dummy"); err != nil {
			t.Fatal(err)
		}
	}
	got := getUnusedDatabases(t, rt, cookie)
	if len(got.Secrets) != 1 || got.Secrets[0].Owner != "gone-app" {
		t.Fatalf("orphaned secrets = %+v, want only gone-app", got.Secrets)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodDelete, "/api/v1/apps/orders/secrets/DB_PASSWORD?force=true", ""))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("delete of a database secret = %d, want 404: %s", rec.Code, rec.Body.String())
	}
	if ok, err := db.HasSecretValue(ctx, "orders", "DB_PASSWORD"); err != nil || !ok {
		t.Fatalf("database secret kept = %v, %v", ok, err)
	}
}
