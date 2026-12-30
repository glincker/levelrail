package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/reconcile/database"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func TestForkSafePreviewPolicy(t *testing.T) {
	tests := []struct {
		name, strategy, want string
		fork, noted          bool
	}{
		{"same repo keeps shared", store.PreviewDatabaseStrategyShared, store.PreviewDatabaseStrategyShared, false, false},
		{"same repo keeps seed", store.PreviewDatabaseStrategySeed, store.PreviewDatabaseStrategySeed, false, false},
		{"fork never shares", store.PreviewDatabaseStrategyShared, store.PreviewDatabaseStrategyNone, true, true},
		{"fork seed starts empty", store.PreviewDatabaseStrategySeed, store.PreviewDatabaseStrategyFresh, true, true},
		{"fork keeps fresh", store.PreviewDatabaseStrategyFresh, store.PreviewDatabaseStrategyFresh, true, false},
		{"fork keeps none", store.PreviewDatabaseStrategyNone, store.PreviewDatabaseStrategyNone, true, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, notes := forkSafePreviewPolicy(tt.fork, store.PreviewAppSettings{
				DatabaseStrategy: tt.strategy, SeedDatabase: "maindb", AllowForkSecrets: true,
			})
			if got.DatabaseStrategy != tt.want {
				t.Errorf("strategy = %q, want %q", got.DatabaseStrategy, tt.want)
			}
			if (len(notes) > 0) != tt.noted {
				t.Errorf("notes = %v, want noted = %v", notes, tt.noted)
			}
		})
	}
}

func TestForkSafeDatabases(t *testing.T) {
	in := map[string]spec.Database{
		"main": {Engine: "postgres", EphemeralInPreviews: true, SeedFrom: spec.SeedFromLatest},
		"jobs": {Engine: "redis", IsolatedInPreviews: true},
	}
	got := forkSafeDatabases(true, in)
	if got["main"].SeedFrom != "" || got["jobs"].IsolatedInPreviews {
		t.Errorf("fork databases = %+v, want no seed and no isolation", got)
	}
	if in["main"].SeedFrom == "" || !in["jobs"].IsolatedInPreviews {
		t.Error("the saved git source was changed")
	}
	if same := forkSafeDatabases(false, in); same["main"].SeedFrom == "" || !same["jobs"].IsolatedInPreviews {
		t.Errorf("same repo databases changed: %+v", same)
	}
}

func forkPush(rt *Router, secret, action, sha string) int {
	return sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom(action, 42, sha, "main", "mallory/web")).Code
}

// connectToProduction puts web-pr-42 in the state an earlier version could leave: the app's own
// database attached and linked, and a database of its own whose origin is not recorded.
func connectToProduction(t *testing.T, db *store.DB, previewID string) {
	t.Helper()
	ctx := context.Background()
	seedDatabase(t, db, "main")
	seedDatabase(t, db, "web-pr-42-db-old")
	if err := db.UpdateServiceDatabaseAttachment(ctx, "web-pr-42", &store.DatabaseAttachment{DatabaseName: "main", EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceDatabaseEnvVar(ctx, "web-pr-42", "LEDGER", &store.DatabaseEnvRef{Database: "main", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePreviewEphemeralDatabase(ctx, store.PreviewEphemeralDatabase{
		ID: "old1", PreviewEnvironmentID: previewID, DatabaseName: "web-pr-42-db-old", SourceKey: "old", Engine: store.EnginePostgres, Version: "16",
		Status: store.PreviewEphemeralDatabaseStatusProvisioned, CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
}

func previewRow42(t *testing.T, db *store.DB) *store.PreviewEnvironment {
	t.Helper()
	row, err := db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 42)
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func previewService42(t *testing.T, db *store.DB) *store.DesiredService {
	t.Helper()
	svc, err := db.GetDesiredService(context.Background(), "web-pr-42")
	if err != nil {
		t.Fatal(err)
	}
	return svc
}

func TestForkPreviewCleanup_AtStart(t *testing.T) {
	for _, tt := range []struct {
		name, headRepo string
		fork           bool
	}{
		{"fork loses what it could reach", "mallory/web", true},
		{"same repository keeps it", "org/web", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, secret, _ := setUpPreviewAppWithDatabase(t)
			allowForkPreviews(t, db, false)
			if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", tt.headRepo)); rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			connectToProduction(t, db, previewRow42(t, db).ID)

			// The second start must find nothing left to do.
			for range 2 {
				rt.startForkPreviewCleanup(context.Background())
				svc := previewService42(t, db)
				if (svc.DatabaseAttachment == nil) != tt.fork || (len(svc.DatabaseEnv) == 0) != tt.fork {
					t.Fatalf("attachment = %+v, links = %v before containers start, want removed = %v", svc.DatabaseAttachment, svc.DatabaseEnv, tt.fork)
				}
				rt.previewDeploys.Wait()
				if got := databaseGone(t, db, "web-pr-42-db-old"); got != tt.fork {
					t.Fatalf("old database gone = %v, want %v", got, tt.fork)
				}
				if databaseGone(t, db, "web-pr-42-db-main") {
					t.Fatal("the database created empty for this preview was removed")
				}
				if databaseGone(t, db, "main") {
					t.Fatal("the app's own database was removed")
				}
			}
		})
	}
}

func TestForkPreviewCleanup_SaysWhyAnOldPreviewStopped(t *testing.T) {
	rt, db, secret, _ := setUpPreviewAppWithDatabase(t)
	allowForkPreviews(t, db, false)
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusOK {
		t.Fatalf("open: status = %d", code)
	}
	// A deploy by the old version left no mark.
	svc := previewService42(t, db)
	delete(svc.Labels, forkSecuredLabel)
	if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
	rt.startForkPreviewCleanup(context.Background())
	rt.previewDeploys.Wait()
	if got := previewRow42(t, db).StatusReason; got != forkUpgradeStopReason || !previewService42(t, db).Suspended {
		t.Fatalf("reason = %q, want a stopped preview that says why", got)
	}
	if code := forkPush(rt, secret, "synchronize", "sha2"); code != http.StatusOK {
		t.Fatalf("push: status = %d", code)
	}
	if got := previewRow42(t, db).StatusReason; strings.Contains(got, forkUpgradeStopReason) {
		t.Fatalf("reason after the next deploy = %q", got)
	}
}

func TestForkPreviewCleanup_KeepsAnAppThatOnlyHasThePreviewName(t *testing.T) {
	rt, db, _, _ := setUpPreviewApp(t)
	ctx := context.Background()
	seedApp(t, db, "web-pr-42")
	seedDatabase(t, db, "main")
	if err := db.UpdateServiceDatabaseAttachment(ctx, "web-pr-42", &store.DatabaseAttachment{DatabaseName: "main", EnvVar: "DATABASE_URL", Field: "url"}); err != nil {
		t.Fatal(err)
	}
	if err := db.SavePreviewEnvironment(ctx, store.PreviewEnvironment{
		ID: "held1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", Status: store.PreviewStatusFailed,
		IsFork: true, HeadRepo: "mallory/web", CreatedAt: "2099-01-01T00:00:00Z", UpdatedAt: "2099-01-01T00:00:00Z",
	}); err != nil {
		t.Fatal(err)
	}
	rt.startForkPreviewCleanup(ctx)
	rt.previewDeploys.Wait()
	if previewService42(t, db).DatabaseAttachment == nil {
		t.Fatal("an app that is not the preview lost its database")
	}
}

func TestForkPreview_NextPushDetachesOrRefuses(t *testing.T) {
	rt, db, secret, runtime := setUpPreviewAppWithDatabase(t)
	builder := rt.builder.(*sequencedBuilder)
	allowForkPreviews(t, db, false)
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusOK {
		t.Fatalf("open: status = %d", code)
	}
	connectToProduction(t, db, previewRow42(t, db).ID)
	runtime.seed(database.ContainerName("web-pr-42-db-old"))
	runtime.removeErr = errors.New("engine unavailable")
	builds := len(builder.calls)

	if code := forkPush(rt, secret, "synchronize", "sha2"); code != http.StatusInternalServerError {
		t.Fatalf("status with the old database still there = %d, want 500", code)
	}
	if len(builder.calls) != builds {
		t.Fatal("new fork code was deployed next to a database of unknown origin")
	}
	if row := previewRow42(t, db); row.Status != store.PreviewStatusFailed {
		t.Fatalf("preview status = %q, want failed", row.Status)
	}
	if previewService42(t, db).DatabaseAttachment != nil {
		t.Fatal("the app's database is still attached after the refused deploy")
	}

	runtime.removeErr = nil
	if code := forkPush(rt, secret, "synchronize", "sha3"); code != http.StatusOK {
		t.Fatalf("retry: status = %d", code)
	}
	svc := previewService42(t, db)
	if !databaseGone(t, db, "web-pr-42-db-old") || databaseGone(t, db, "web-pr-42-db-main") || len(svc.DatabaseEnv) != 0 {
		t.Fatalf("after the retry: links = %v, want only the preview's own empty database", svc.DatabaseEnv)
	}
}

func TestForkPreview_BranchNameSelectsNothing(t *testing.T) {
	contexts := map[string]string{"deploy-preview": "CTX_PREVIEW", "branch:*": "CTX_ANY", "branch:feature-x": "CTX_BRANCH"}
	for _, tt := range []struct {
		name, headRepo string
		want           bool
	}{
		{"fork", "mallory/web", false},
		{"same repository", "org/web", true},
	} {
		check := func(t *testing.T, env map[string]spec.EnvVar, keys ...string) {
			t.Helper()
			if _, ok := env["CTX_PREVIEW"]; !ok {
				t.Fatalf("env = %v, want the pull request context applied", previewEnvKeyList(env))
			}
			got := false
			for _, k := range keys {
				_, ok := env[k]
				got = got || ok
			}
			if got != tt.want {
				t.Errorf("env = %v, want branch settings %v applied = %v", previewEnvKeyList(env), keys, tt.want)
			}
		}
		t.Run(tt.name+" single", func(t *testing.T) {
			rt, db, secret, builder := setUpPreviewApp(t)
			ctx := context.Background()
			allowForkPreviews(t, db, true)
			for name, key := range contexts {
				if err := db.SaveAppContextConfig(ctx, store.AppContextConfig{AppName: "web", Context: name, Env: map[string]string{key: "x"}}); err != nil {
					t.Fatal(err)
				}
			}
			if _, err := db.SetServiceBranchEnvOverride(ctx, "web", "feature-*", "OVERRIDE", "x", false); err != nil {
				t.Fatal(err)
			}
			rec := sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", tt.headRepo))
			if rec.Code != http.StatusOK || len(builder.calls) != 1 {
				t.Fatalf("status = %d, builds = %d, body = %s", rec.Code, len(builder.calls), rec.Body.String())
			}
			check(t, builder.calls[0].Service.Env, "CTX_ANY", "CTX_BRANCH")
			check(t, builder.calls[0].Service.Env, "OVERRIDE")
		})
		t.Run(tt.name+" several services", func(t *testing.T) {
			rt, _, _, seq := setUpPreviewApp(t)
			rec := &recordingMultiBuilder{sequencedBuilder: seq}
			rt.builder = rec
			api := spec.Service{Port: 8080, Contexts: map[string]spec.ContextConfig{}}
			for name, key := range contexts {
				api.Contexts[name] = spec.ContextConfig{Env: map[string]string{key: "x"}}
			}
			vars := previewEnvVars{PRNumber: 42, Branch: "feature-x", Fork: !tt.want, Policy: store.PreviewAppSettings{AllowForkSecrets: true}}
			gs := store.GitSource{Services: map[string]spec.Service{"api": api}}
			if _, _, err := rt.deployPreviewMulti(context.Background(), "web", "web-pr-42", gs, t.TempDir(), "sha1", "", vars); err != nil {
				t.Fatal(err)
			}
			check(t, rec.multi[0].Services["api"].Env, "CTX_ANY", "CTX_BRANCH")
		})
	}
}

func TestForkPreview_InheritedSecretHoldingADatabaseURLIsRefused(t *testing.T) {
	for _, tt := range []struct {
		name, value string
		refused     bool
	}{
		{"database url", "postgres://u:" + prodSecretValue + "@db/prod", true},
		{"other secret", "plain-token", false},
	} {
		t.Run(tt.name+" single", func(t *testing.T) {
			rt, db, secret, builder := setUpPreviewApp(t)
			withPreviewSecrets(t, rt)
			ctx := context.Background()
			allowForkPreviews(t, db, true)
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 3000, SecretEnv: []store.SecretEnvRef{{Name: "LEDGER"}}}); err != nil {
				t.Fatal(err)
			}
			if err := rt.secrets.SetValueGuarded(ctx, "web-pr-42", "LEDGER", tt.value, true); err != nil {
				t.Fatal(err)
			}
			forkPush(rt, secret, "opened", "sha1")
			if (len(builder.calls) == 0) != tt.refused {
				t.Fatalf("builds = %d, want refused = %v", len(builder.calls), tt.refused)
			}
			if !tt.refused {
				return
			}
			row := previewRow42(t, db)
			if row.Status != store.PreviewStatusFailed || !strings.Contains(row.StatusReason, "LEDGER") || strings.Contains(row.StatusReason, prodSecretValue) {
				t.Fatalf("row = %q %q, want failed naming only the key", row.Status, row.StatusReason)
			}
		})
		t.Run(tt.name+" several services", func(t *testing.T) {
			rt, _, _, seq := setUpPreviewApp(t)
			withPreviewSecrets(t, rt)
			rec := &recordingMultiBuilder{sequencedBuilder: seq}
			rt.builder = rec
			ctx := context.Background()
			if err := rt.secrets.SetValueGuarded(ctx, "web-pr-42-api", "LEDGER", tt.value, true); err != nil {
				t.Fatal(err)
			}
			gs := store.GitSource{Services: map[string]spec.Service{"api": {Port: 8080, Env: map[string]spec.EnvVar{"LEDGER": {Secret: true}}}}}
			vars := previewEnvVars{PRNumber: 42, Branch: "feature-x", Fork: true, Policy: store.PreviewAppSettings{AllowForkSecrets: true}}
			_, _, err := rt.deployPreviewMulti(ctx, "web", "web-pr-42", gs, t.TempDir(), "sha1", "", vars)
			if (err != nil) != tt.refused || (len(rec.multi) == 0) != tt.refused {
				t.Fatalf("err = %v, builds = %d, want refused = %v", err, len(rec.multi), tt.refused)
			}
		})
	}
}

func TestForkPreview_EnvironmentTagFollowsTheSecretsOptIn(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	builder.errs = []error{nil, nil, errors.New("build failed")}
	want := func(step, env string) {
		t.Helper()
		if svc, row := previewService42(t, db), previewRow42(t, db); svc.EnvironmentID != env || row.EnvironmentID != env {
			t.Fatalf("%s: service environment = %q, preview environment = %q, want %q", step, svc.EnvironmentID, row.EnvironmentID, env)
		}
	}

	allowForkPreviews(t, db, true)
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusOK {
		t.Fatalf("open: status = %d", code)
	}
	want("with the opt-in", previewTierEnvironmentID("web"))

	allowForkPreviews(t, db, false)
	if code := forkPush(rt, secret, "synchronize", "sha2"); code != http.StatusOK {
		t.Fatalf("second push: status = %d", code)
	}
	want("after the opt-in was removed", "")

	if code := forkPush(rt, secret, "synchronize", "sha3"); code != http.StatusInternalServerError {
		t.Fatalf("failed build: status = %d, want 500", code)
	}
	if svc := previewService42(t, db); svc.EnvironmentID != "" {
		t.Fatalf("a failed deploy tagged the fork preview with %q", svc.EnvironmentID)
	}
}

func TestForkPreviewCleanup_StopsWhatAnEarlierVersionDeployed(t *testing.T) {
	for _, tt := range []struct {
		name, headRepo string
		fork           bool
	}{
		{"fork", "mallory/web", true},
		{"same repository", "org/web", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, secret, builder := setUpPreviewApp(t)
			cookie := loginTestSession(t, rt, db)
			ctx := context.Background()
			allowForkPreviews(t, db, true)
			push := func(action, sha string) {
				t.Helper()
				if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom(action, 42, sha, "main", tt.headRepo)); rec.Code != http.StatusOK {
					t.Fatalf("%s: status = %d, body = %s", action, rec.Code, rec.Body.String())
				}
			}
			push("opened", "sha1")
			// An earlier version saved no mark, and could save any env.
			if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-42", Image: "img:v1", Port: 3000, Env: map[string]string{"LEDGER": "x"}}); err != nil {
				t.Fatal(err)
			}
			allowForkPreviews(t, db, false)

			rt.startForkPreviewCleanup(ctx)
			svc := previewService42(t, db)
			if svc.Suspended != tt.fork || (svc.EnvironmentID == "") != tt.fork {
				t.Fatalf("suspended = %v, environment = %q before containers start, want stopped = %v", svc.Suspended, svc.EnvironmentID, tt.fork)
			}
			rt.previewDeploys.Wait()
			if web, err := db.GetDesiredService(ctx, "web"); err != nil || web.Suspended {
				t.Fatalf("app = %+v, %v, want it left running", web, err)
			}
			if !tt.fork {
				return
			}
			if rec := postPreviewAction(t, rt, cookie, 42, "wake", ""); rec.Code != http.StatusConflict || !previewService42(t, db).Suspended {
				t.Fatalf("wake: status = %d, want 409 and still stopped", rec.Code)
			}

			builder.errs = []error{nil, errors.New("build failed")}
			if code := forkPush(rt, secret, "synchronize", "sha2"); code != http.StatusInternalServerError || !previewService42(t, db).Suspended {
				t.Fatalf("failed deploy: status = %d, want 500 and still stopped", code)
			}
			push("synchronize", "sha3")
			rt.startForkPreviewCleanup(ctx)
			rt.previewDeploys.Wait()
			if previewService42(t, db).Suspended {
				t.Fatal("the preview is stopped after a deploy with the fork limits")
			}
		})
	}
}

func TestForkPreviewCleanup_RetriesAFailedRestart(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	allowForkPreviews(t, db, false)
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusOK {
		t.Fatalf("open: status = %d", code)
	}
	// The state after a detach that was saved and a restart that was not.
	if err := db.MarkServicesEnvDirty(ctx, []string{"web-pr-42"}); err != nil {
		t.Fatal(err)
	}
	before := previewService42(t, db).RestartNonce
	if err := rt.eachForkPreview(ctx, rt.secureForkPreview); err != nil {
		t.Fatal(err)
	}
	if svc := previewService42(t, db); svc.EnvDirty || svc.RestartNonce == before {
		t.Fatalf("env dirty = %v, nonce changed = %v, want the container restarted", svc.EnvDirty, svc.RestartNonce != before)
	}
}

type failingPreviewUpdate struct{ PreviewEnvironmentStore }

func (failingPreviewUpdate) UpdatePreviewEnvironment(context.Context, store.PreviewEnvironment) error {
	return errors.New("database is locked")
}

// unmarkForkPreview leaves web-pr-42 as a deploy by the old version did.
func unmarkForkPreview(t *testing.T, db *store.DB) {
	t.Helper()
	svc := previewService42(t, db)
	delete(svc.Labels, forkSecuredLabel)
	if err := db.SaveDesiredService(context.Background(), *svc); err != nil {
		t.Fatal(err)
	}
}

func TestForkPreviewCleanup_FailedReasonWriteStillStopsAndDetaches(t *testing.T) {
	rt, db, secret, _ := setUpPreviewAppWithDatabase(t)
	ctx := context.Background()
	allowForkPreviews(t, db, false)
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusOK {
		t.Fatalf("open: status = %d", code)
	}
	connectToProduction(t, db, previewRow42(t, db).ID)
	unmarkForkPreview(t, db)
	const at = "2099-01-01T00:00:00Z"
	if err := db.CreateAppIfAbsent(ctx, store.App{ID: "web-pr-42", Name: "web-pr-42", CreatedAt: at, UpdatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web-pr-42-worker", Image: "img:v1", Port: 3000}); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web-pr-42", "web-pr-42-worker"} {
		if err := db.UpdateServiceApp(ctx, name, "web-pr-42"); err != nil {
			t.Fatal(err)
		}
	}
	saved := rt.previewEnvironments
	rt.previewEnvironments = failingPreviewUpdate{saved}

	if err := rt.eachForkPreview(ctx, rt.disconnectForkPreview); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"web-pr-42", "web-pr-42-worker"} {
		if svc, err := db.GetDesiredService(ctx, name); err != nil || !svc.Suspended {
			t.Fatalf("%s = %+v, %v, want stopped", name, svc, err)
		}
	}
	if svc := previewService42(t, db); svc.DatabaseAttachment != nil || len(svc.DatabaseEnv) != 0 {
		t.Fatalf("attachment = %+v, links = %v, want detached", svc.DatabaseAttachment, svc.DatabaseEnv)
	}

	rt.previewEnvironments = saved
	if err := rt.eachForkPreview(ctx, rt.disconnectForkPreview); err != nil {
		t.Fatal(err)
	}
	if got := previewRow42(t, db).StatusReason; got != forkUpgradeStopReason {
		t.Fatalf("reason after the retry = %q", got)
	}
}

func TestForkPreviewCleanup_SaysWhyASleepingPreviewStopped(t *testing.T) {
	rt, db, secret, _ := setUpPreviewApp(t)
	ctx := context.Background()
	allowForkPreviews(t, db, false)
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusOK {
		t.Fatalf("open: status = %d", code)
	}
	unmarkForkPreview(t, db)
	if err := db.SetAppSleepIdle(ctx, "web-pr-42", 30, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := db.UpdateServiceSuspended(ctx, "web-pr-42", true); err != nil {
		t.Fatal(err)
	}
	if err := db.SetAppSleeping(ctx, "web-pr-42", true, time.Now()); err != nil {
		t.Fatal(err)
	}

	if err := rt.eachForkPreview(ctx, rt.disconnectForkPreview); err != nil {
		t.Fatal(err)
	}
	if got := previewRow42(t, db).StatusReason; got != forkUpgradeStopReason {
		t.Fatalf("reason = %q, want the stopped preview to say why", got)
	}
}

type fixedPreviewLister struct {
	PreviewEnvironmentStore
	rows []store.PreviewEnvironment
}

func (f fixedPreviewLister) ListPreviewEnvironments(context.Context) ([]store.PreviewEnvironment, error) {
	return f.rows, nil
}

func TestEachForkPreview_SkipsRowsThatChangedSinceTheyWereListed(t *testing.T) {
	listed := store.PreviewEnvironment{
		ID: "p1", AppName: "web", PRNumber: 42, PreviewAppID: "web-pr-42", Status: store.PreviewStatusActive,
		IsFork: true, HeadRepo: "mallory/web", CreatedAt: "2026-01-01T00:00:00Z", UpdatedAt: "2026-01-01T00:00:00Z",
	}
	for _, tt := range []struct {
		name   string
		change func(*store.PreviewEnvironment)
		saved  bool
		want   int
	}{
		{"unchanged", func(*store.PreviewEnvironment) {}, true, 1},
		{"removed", func(*store.PreviewEnvironment) {}, false, 0},
		{"replaced", func(p *store.PreviewEnvironment) { p.ID = "p2" }, true, 0},
		{"no longer a fork", func(p *store.PreviewEnvironment) { p.IsFork, p.HeadRepo = false, "org/web" }, true, 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			rt, db, _, _ := setUpPreviewApp(t)
			ctx := context.Background()
			now := listed
			tt.change(&now)
			if tt.saved {
				if err := db.SavePreviewEnvironment(ctx, now); err != nil {
					t.Fatal(err)
				}
			}
			rt.previewEnvironments = fixedPreviewLister{rt.previewEnvironments, []store.PreviewEnvironment{listed}}
			calls := 0
			err := rt.eachForkPreview(ctx, func(context.Context, store.PreviewEnvironment) error { calls++; return nil })
			if err != nil || calls != tt.want {
				t.Fatalf("calls = %d, err = %v, want %d calls", calls, err, tt.want)
			}
		})
	}
}

func TestForkPreview_UnreadableVaultValueIsRefused(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	seedProdSecrets(t, db)
	allowForkPreviews(t, db, true)
	override := "preview-only"
	if err := db.SetServicePreviewEnvOverride(context.Background(), "web", "API_KEY", &override); err != nil {
		t.Fatal(err)
	}
	if code := forkPush(rt, secret, "opened", "sha1"); code != http.StatusInternalServerError || len(builder.calls) != 0 {
		t.Fatalf("status = %d, builds = %d, want 500 and no build", code, len(builder.calls))
	}
	if row := previewRow42(t, db); row.Status != store.PreviewStatusFailed || !strings.Contains(row.StatusReason, "VAULT_TOKEN") {
		t.Fatalf("row = %q %q, want failed naming VAULT_TOKEN", row.Status, row.StatusReason)
	}
}
