package api

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/secretconn"
	"github.com/glincker/levelrail/internal/secretsource"
	"github.com/glincker/levelrail/internal/store"
)

func TestPreviewImageTagAndMigrateValidation(t *testing.T) {
	if got := previewImageTag("ghcr.io/org/app:pr-{number}-{short_sha}-{branch}", 42, "abcdef1234567", "feat/x y"); got != "ghcr.io/org/app:pr-42-abcdef1-feat-x-y" {
		t.Fatalf("tag = %q", got)
	}
	if previewImageTag("", 1, "a", "b") != "" {
		t.Fatal("empty template must stay empty")
	}
	s := store.DefaultPreviewAppSettings("a")
	bad := "ghcr.io/org/app:latest"
	if msg := applyPreviewMigrateFields(&s, setPreviewPolicyRequest{ImageTagTemplate: &bad}); !strings.Contains(msg, "{number}") {
		t.Fatalf("template without placeholder accepted: %q", msg)
	}
	cmd, ok := " npm run migrate ", "ghcr.io/org/app:pr-{number}"
	timeout := 90
	if msg := applyPreviewMigrateFields(&s, setPreviewPolicyRequest{MigrateCommand: &cmd, ImageTagTemplate: &ok, MigrateTimeoutSeconds: &timeout}); msg != "" {
		t.Fatalf("valid fields rejected: %q", msg)
	}
	if s.MigrateCommand != "npm run migrate" || previewMigrateTimeout(s).Seconds() != 90 {
		t.Fatalf("settings = %+v", s)
	}
}

func TestRunPreviewMigrateDatabaseReadiness(t *testing.T) {
	rt := &Router{}
	s := store.DefaultPreviewAppSettings("a")
	if note, err := rt.runPreviewMigrate(context.Background(), "a-pr-1", s, true); note != "" || err != nil {
		t.Fatalf("no command must be a no-op, got %q %v", note, err)
	}
	s.MigrateCommand = "npm run migrate"
	for _, strategy := range []string{store.PreviewDatabaseStrategyShared} {
		s.DatabaseStrategy = strategy
		if _, err := rt.runPreviewMigrate(context.Background(), "a-pr-1", s, false); err == nil || !strings.Contains(err.Error(), "cannot be verified") {
			t.Fatalf("%s: err = %v", strategy, err)
		}
	}
	for _, strategy := range []string{store.PreviewDatabaseStrategySeed, store.PreviewDatabaseStrategyFresh} {
		s.DatabaseStrategy = strategy
		if err := previewMigrateDatabaseGuard(s, false); err != nil {
			t.Fatalf("%s must be allowed: %v", strategy, err)
		}
	}
	s.DatabaseStrategy = store.PreviewDatabaseStrategyNone
	if _, err := rt.runPreviewMigrate(context.Background(), "a-pr-1", s, true); err == nil {
		t.Fatal("app.yaml databases must be refused")
	}
	// A seed that cannot run must stop the migration, not leave an empty database.
	_, err := rt.seedPreviewDatabase(context.Background(), "main", store.PreviewEphemeralDatabase{DatabaseName: "a-pr-1-db"}, "postgres", true)
	if err == nil || !strings.Contains(err.Error(), "migration skipped") {
		t.Fatalf("seed without runner under migrate: %v", err)
	}
	if notes, err := rt.seedPreviewDatabase(context.Background(), "main", store.PreviewEphemeralDatabase{DatabaseName: "a-pr-1-db"}, "postgres", false); err != nil || len(notes) != 1 {
		t.Fatalf("seed without runner, no migrate: %v %v", notes, err)
	}
}

func TestWaitPreviewDatabaseReady(t *testing.T) {
	ctx := context.Background()
	up := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execReader: io.NopCloser(strings.NewReader(""))}
	if err := waitPreviewDatabaseReady(ctx, up, "db-x", "postgres", time.Second); err != nil || up.gotCmd[0] != "pg_isready" {
		t.Fatalf("ready database: err=%v cmd=%v", err, up.gotCmd)
	}
	for engine, tool := range map[string]string{"mysql": "mysqladmin ping -h 127.0.0.1", "mariadb": "mariadb-admin ping -h 127.0.0.1"} {
		rtm := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execReader: io.NopCloser(strings.NewReader(""))}
		if err := waitPreviewDatabaseReady(ctx, rtm, "db-x", engine, time.Second); err != nil || !strings.Contains(strings.Join(rtm.gotCmd, " "), tool) {
			t.Fatalf("ready %s: err=%v cmd=%v", engine, err, rtm.gotCmd)
		}
		rtm = &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execErr: errors.New("refused")}
		if err := waitPreviewDatabaseReady(ctx, rtm, "db-x", engine, time.Millisecond); err == nil {
			t.Fatalf("%s that never answers must fail closed", engine)
		}
	}
	down := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1", Running: true}, execErr: errors.New("refused")}
	if err := waitPreviewDatabaseReady(ctx, down, "db-x", "postgres", time.Millisecond); err == nil || !strings.Contains(err.Error(), "not ready") {
		t.Fatalf("unready database must time out: %v", err)
	}
	stopped := &fakeExecAppRuntime{inspectState: &docker.ContainerState{ID: "c1"}}
	if err := waitPreviewDatabaseReady(ctx, stopped, "db-x", "postgres", time.Millisecond); err == nil || stopped.execCalls != 0 {
		t.Fatalf("stopped container must not be probed: %v", err)
	}
	if err := waitPreviewDatabaseReady(ctx, up, "db-x", "redis", time.Second); err == nil || !strings.Contains(err.Error(), "cannot be verified") {
		t.Fatalf("unprobed engine must fail closed: %v", err)
	}
}

func TestCheckPreviewMigrateEnv(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	vars := previewEnvVars{PRNumber: 42, Branch: "dev", Policy: store.PreviewAppSettings{MigrateCommand: "migrate", DatabaseStrategy: store.PreviewDatabaseStrategyFresh}}
	attach := func(app, name string) {
		t.Helper()
		if err := db.UpdateServiceDatabaseAttachment(ctx, app, &store.DatabaseAttachment{DatabaseName: name, EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"main", "copy"} {
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: "postgres", Version: "16"}); err != nil {
			t.Fatal(err)
		}
	}
	save := func(env map[string]string) {
		t.Helper()
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-42", Image: "img", Port: 80, Env: env}); err != nil {
			t.Fatal(err)
		}
	}
	check := func(want string) {
		t.Helper()
		err := rt.checkPreviewMigrateEnv(ctx, "web", "web-pr-42", store.GitSource{Branch: "main"}, vars)
		if want == "" && err != nil || want != "" && (err == nil || !strings.Contains(err.Error(), want)) {
			t.Fatalf("err = %v, want %q", err, want)
		}
	}
	save(map[string]string{"FOO": "bar", "DATABASE_URL": "stale"})
	attach("web", "main")
	attach("web-pr-42", "copy")
	check("")
	attach("web-pr-42", "main")
	check("production database main")
	attach("web-pr-42", "copy")
	save(map[string]string{"DIRECT_URL": "postgres://prod"})
	check("DIRECT_URL")
	staging := "postgres://staging"
	if err := db.SetServicePreviewEnvOverride(ctx, "web", "DIRECT_URL", &staging); err != nil {
		t.Fatal(err)
	}
	check("")
}

func TestCheckPreviewDatabaseIsolation_ReadsStoredValues(t *testing.T) {
	const prodURL = "postgres://u:hidden-password@prod/db" //nolint:gosec // fake fixture, not a real credential
	override := "postgres://staging"
	secretEnv := []store.SecretEnvRef{{Name: "PRIMARY"}}
	vaultEnv := func(ref store.VaultEnvRef) map[string]store.VaultEnvRef {
		return map[string]store.VaultEnvRef{"PRIMARY": ref}
	}
	tests := []struct {
		name     string
		svc      store.DesiredService
		secret   string
		failRead bool
		override *string
		want     string
	}{
		{name: "secret holds a database URL", svc: store.DesiredService{SecretEnv: secretEnv}, secret: prodURL, want: "PRIMARY may point at production"},
		{name: "secret holds something else", svc: store.DesiredService{SecretEnv: secretEnv}, secret: "https://api.example"}, //nolint:gosec // fake fixture, not a real credential
		{name: "optional secret without a value", svc: store.DesiredService{SecretEnv: secretEnv}},
		{name: "required secret without a value", svc: store.DesiredService{SecretEnv: []store.SecretEnvRef{{Name: "PRIMARY", Required: true}}}, want: "PRIMARY could not be read"},
		{name: "secret cannot be read", svc: store.DesiredService{SecretEnv: secretEnv}, secret: prodURL, failRead: true, want: "PRIMARY could not be read"},
		{name: "explicit override is not read", svc: store.DesiredService{SecretEnv: secretEnv}, failRead: true, override: &override},
		{name: "reference holds a database URL", svc: store.DesiredService{VaultEnv: vaultEnv(store.VaultEnvRef{Conn: "team", Path: "app", Key: "url"})}, want: "PRIMARY may point at production"},
		{name: "reference holds something else", svc: store.DesiredService{VaultEnv: vaultEnv(store.VaultEnvRef{Conn: "team", Path: "app", Key: "api"})}},
		{name: "unknown connection", svc: store.DesiredService{VaultEnv: vaultEnv(store.VaultEnvRef{Conn: "gone", Path: "app", Key: "url"})}, want: "PRIMARY could not be read"},
		{name: "unvetted reference", svc: store.DesiredService{VaultEnv: vaultEnv(store.VaultEnvRef{Conn: "team", Path: "app", Key: "api", Unvetted: true})}, want: "PRIMARY could not be read"},
		{name: "legacy vault not configured", svc: store.DesiredService{VaultEnv: vaultEnv(store.VaultEnvRef{Path: "app", Key: "api"})}, want: "PRIMARY could not be read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, _, _ := setUpPreviewApp(t)
			ctx := context.Background()
			sec := &fakeProviderSecrets{vals: map[string]string{}, fail: map[string]error{}}
			if tt.secret != "" {
				sec.vals[sec.k("web-pr-42", "PRIMARY")] = tt.secret
			}
			if tt.failRead {
				sec.fail["exists"] = errors.New("cannot decrypt " + prodURL)
			}
			rt.secrets = sec
			sources := secretsource.NewResolver()
			if err := sources.Register("team", secretsource.NewFake("team").Set("app", "url", prodURL).Set("app", "api", "https://api.example")); err != nil {
				t.Fatal(err)
			}
			rt.SetSecretConnections(&secretconn.Service{Rows: db, Envs: db, Secrets: sec, Vault: db, Sources: sources})
			tt.svc.Name, tt.svc.Image, tt.svc.Port = "web-pr-42", "img", 80
			if err := db.SaveDesiredService(ctx, tt.svc); err != nil {
				t.Fatal(err)
			}
			if tt.override != nil {
				if err := db.SetServicePreviewEnvOverride(ctx, "web", "PRIMARY", tt.override); err != nil {
					t.Fatal(err)
				}
			}
			vars := previewEnvVars{PRNumber: 42, Branch: "dev", Policy: store.PreviewAppSettings{DatabaseStrategy: store.PreviewDatabaseStrategyFresh}}
			err := rt.checkPreviewDatabaseIsolation(ctx, "web", "web-pr-42", store.GitSource{Branch: "main"}, vars)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Fatalf("err = %v, want %q", err, tt.want)
			}
			if err != nil && (strings.Contains(err.Error(), "hidden-password") || strings.Contains(err.Error(), "decrypt")) {
				t.Fatalf("error carries more than key names: %v", err)
			}
		})
	}
}

func TestPreviewPolicy_SeedDatabaseNeedsAccessToIt(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	seedDatabase(t, db, "prod")
	plain := seedMatrixToken(t, db, "seeder", []string{AbilityRoot})
	put := func() int {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/apps/web/preview-policy", strings.NewReader(`{"database_strategy":"seed","seed_database":"prod"}`))
		req.Header.Set("Authorization", "Bearer "+plain)
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, req)
		return rec.Code
	}
	attachDoc(t, db, stmtDoc("Deny", `"read:sensitive"`, `"database:prod"`), store.PrincipalTypeToken, "seeder")
	if code := put(); !routeDenied(t, code) {
		t.Fatalf("status = %d, a caller without access to the database must not seed from it", code)
	}
	if s := rt.previewSettings(context.Background(), "web"); s.SeedDatabase != "" {
		t.Fatalf("a refused request saved seed_database %q", s.SeedDatabase)
	}
	plain = seedMatrixToken(t, db, "allowed", []string{AbilityRoot})
	if code := put(); code != http.StatusOK {
		t.Fatalf("status = %d, want 200 for a caller with access", code)
	}
}
