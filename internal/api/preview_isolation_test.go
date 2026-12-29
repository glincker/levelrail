package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const prodSecretValue = "prod-secret-value-not-real"

// seedProdSecrets gives app "web" a production env that mixes plain values,
// secret refs, vault refs, database links and database-looking names.
func seedProdSecrets(t *testing.T, db *store.DB) {
	t.Helper()
	err := db.SaveDesiredService(context.Background(), store.DesiredService{
		Name: "web", Image: "img:v1", Port: 3000,
		Env: map[string]string{
			"FOO":          "bar",
			"DATABASE_URL": "postgres://u:" + prodSecretValue + "@db/prod",
			"REDIS_URL":    "redis://:" + prodSecretValue + "@cache",
			"PG_PASSWORD":  prodSecretValue,
			"DB_HOST":      "prod-db",
		},
		SecretEnv: []store.SecretEnvRef{{Name: "API_KEY"}, {Name: "DATABASE_PASSWORD"}},
		VaultEnv:  map[string]store.VaultEnvRef{"VAULT_TOKEN": {Path: "kv/app", Key: "token"}},
	})
	if err != nil {
		t.Fatalf("seed production service: %v", err)
	}
}

func allowForkPreviews(t *testing.T, db *store.DB, secrets bool) {
	t.Helper()
	s := store.PreviewAppSettings{AppName: "web", OnLimit: store.PreviewOnLimitEvictOldest, AllowForkPreviews: true, AllowForkSecrets: secrets}
	if err := db.SavePreviewAppSettings(context.Background(), s); err != nil {
		t.Fatalf("save preview settings: %v", err)
	}
}

func previewEnvKeyList(env map[string]spec.EnvVar) []string {
	out := make([]string, 0, len(env))
	for k := range env {
		out = append(out, k)
	}
	return out
}

func TestPreviewSecrets_ForkPreviewReceivesNoProductionEnv(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	seedProdSecrets(t, db)
	// Operator allows fork previews but not fork secrets: the default stance.
	allowForkPreviews(t, db, false)

	rec := sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", "mallory/web"))
	if rec.Code != http.StatusOK || len(builder.calls) != 1 {
		t.Fatalf("status = %d, builds = %d, want one deployed fork preview", rec.Code, len(builder.calls))
	}
	env := builder.calls[0].Service.Env
	for k, v := range env {
		if !strings.HasPrefix(k, "PREVIEW_") && k != "PR_NUMBER" {
			t.Errorf("fork preview got env %q = %+v, want only preview metadata", k, v)
		}
		if strings.Contains(v.Value, prodSecretValue) || v.Secret || v.From != "" || v.Vault != nil || v.SecretRef != nil {
			t.Errorf("fork preview env %q carries production material: %+v", k, v)
		}
	}
	if !builder.calls[0].Preview {
		t.Error("deploy request is not marked as a preview")
	}
}

func TestPreviewSecrets_SameRepoPreviewDropsProductionDatabaseCredentials(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	seedProdSecrets(t, db)

	rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 7, "sha1", "main"))
	if rec.Code != http.StatusOK || len(builder.calls) != 1 {
		t.Fatalf("status = %d, builds = %d", rec.Code, len(builder.calls))
	}
	env := builder.calls[0].Service.Env
	for _, k := range []string{"DATABASE_URL", "REDIS_URL", "PG_PASSWORD", "DB_HOST", "DATABASE_PASSWORD"} {
		if v, ok := env[k]; ok {
			t.Errorf("same repo preview inherited production database setting %q = %+v", k, v)
		}
	}
	for k, v := range env {
		if strings.Contains(v.Value, prodSecretValue) {
			t.Errorf("env %q leaks a production database value", k)
		}
	}
}

func TestPreviewSecrets_ForkWithSecretsOptInStillDropsDatabaseCredentials(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	seedProdSecrets(t, db)
	allowForkPreviews(t, db, true)
	// Neither value can be read here, and a fork preview is refused until an override says what to use.
	override := "preview-only"
	for _, k := range []string{"API_KEY", "VAULT_TOKEN"} {
		if err := db.SetServicePreviewEnvOverride(context.Background(), "web", k, &override); err != nil {
			t.Fatal(err)
		}
	}

	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", "mallory/web"))
	if len(builder.calls) != 1 {
		t.Fatalf("builds = %d, want 1", len(builder.calls))
	}
	env := builder.calls[0].Service.Env
	if _, ok := env["FOO"]; !ok {
		t.Fatalf("opt-in fork preview lost its inherited env: %v", previewEnvKeyList(env))
	}
	for _, k := range []string{"DATABASE_URL", "REDIS_URL", "PG_PASSWORD", "DB_HOST", "DATABASE_PASSWORD"} {
		if _, ok := env[k]; ok {
			t.Errorf("fork secrets opt-in must not carry the production database setting %q", k)
		}
	}
}

func TestPreviewPolicy_NonSharedStrategiesNeverKeepDatabaseLinks(t *testing.T) {
	for _, strategy := range []string{store.PreviewDatabaseStrategyNone, store.PreviewDatabaseStrategyFresh, store.PreviewDatabaseStrategySeed} {
		svc := spec.Service{Env: map[string]spec.EnvVar{
			"FOO":          {Value: "bar"},
			"DATABASE_URL": {Value: "postgres://x"},
			"MYSQL_DSN":    {Secret: true},
			"LINKED":       {From: "maindb.url"},
			"ATTACHED":     {Value: "x"},
		}}
		vars := previewEnvVars{Policy: store.PreviewAppSettings{DatabaseStrategy: strategy}}
		applyPreviewPolicy(&svc, vars, "ATTACHED")
		for _, k := range []string{"DATABASE_URL", "MYSQL_DSN", "LINKED", "ATTACHED"} {
			if _, ok := svc.Env[k]; ok {
				t.Errorf("strategy %q kept %q", strategy, k)
			}
		}
	}
}

func TestPreviewIsolation_SingleServiceSpecHasNoHostMountsOrExtraPrivilege(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	seedProdSecrets(t, db)
	for _, fork := range []string{"org/web", "mallory/web"} {
		builder.calls = nil
		allowForkPreviews(t, db, false)
		sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 9, "sha-"+fork, "main", fork))
		if len(builder.calls) != 1 {
			t.Fatalf("%s: builds = %d, want 1", fork, len(builder.calls))
		}
		svc := builder.calls[0].Service
		if len(svc.Volumes) != 0 || svc.Runtime != nil || len(svc.Files) != 0 {
			t.Errorf("%s: preview spec carries volumes, runtime options or files: %+v", fork, svc)
		}
		if svc.Security != nil && (svc.Security.ReadOnlyRootfs == nil || !*svc.Security.ReadOnlyRootfs) {
			t.Errorf("%s: preview weakened the root filesystem setting: %+v", fork, svc.Security)
		}
		if svc.HostPort != 0 || len(svc.PublishedPorts) != 0 {
			t.Errorf("%s: preview pins host ports: %+v", fork, svc)
		}
		if !builder.calls[0].Preview || builder.calls[0].ServiceName != "web-pr-9" {
			t.Errorf("%s: request = %+v, want its own preview service name", fork, builder.calls[0])
		}
		// The stored production row is only a template: never the preview's own app.
		if builder.calls[0].Stored == nil || builder.calls[0].Stored.Name != "web" {
			t.Errorf("%s: stored template is not the production app", fork)
		}
		sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("closed", 9, "sha-"+fork, "main", fork))
	}
}

type recordingMultiBuilder struct {
	*sequencedBuilder
	multi []deploy.MultiRequest
}

func (r *recordingMultiBuilder) DeploySpec(ctx context.Context, req deploy.MultiRequest, p func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	r.multi = append(r.multi, req)
	return r.sequencedBuilder.DeploySpec(ctx, req, p)
}

func TestPreviewIsolation_MultiServiceNeverAllowsHostBindMountsAndDropsEnv(t *testing.T) {
	rt, _, _, seq := setUpPreviewApp(t)
	rec := &recordingMultiBuilder{sequencedBuilder: seq}
	rt.builder = rec

	gs := store.GitSource{Services: map[string]spec.Service{
		"api": {
			Port: 8080,
			Env: map[string]spec.EnvVar{
				"FOO":          {Value: "bar"},
				"DATABASE_URL": {Value: "postgres://u:" + prodSecretValue + "@db/prod"},
				"API_KEY":      {Secret: true},
			},
			Volumes: []spec.Volume{{HostPath: "/srv/prod-data", Path: "/data"}},
		},
	}}
	for _, fork := range []bool{false, true} {
		rec.multi = nil
		vars := previewEnvVars{PRNumber: 3, Branch: "feat", Fork: fork}
		_, _, _ = rt.deployPreviewMulti(context.Background(), "web", "web-pr-3", gs, "/tmp/src", "abc123", "", vars)
		if len(rec.multi) != 1 {
			t.Fatalf("fork=%v: DeploySpec calls = %d, want 1", fork, len(rec.multi))
		}
		req := rec.multi[0]
		if req.AllowBindMounts {
			t.Errorf("fork=%v: preview fan out may bind host paths", fork)
		}
		if !req.Preview || req.PreviewParent != "web" {
			t.Errorf("fork=%v: request not marked as a preview of web: %+v", fork, req)
		}
		env := req.Services["api"].Env
		if _, ok := env["DATABASE_URL"]; ok {
			t.Errorf("fork=%v: production database url reached the preview", fork)
		}
		if fork {
			if _, ok := env["API_KEY"]; ok {
				t.Error("fork preview inherited a secret env var")
			}
			if _, ok := env["FOO"]; ok {
				t.Error("fork preview inherited a plain env var")
			}
		}
	}
}

func TestPreviewWebhook_InvalidOrMissingSignatureCreatesNothing(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)
	body := githubPullRequestBody("opened", 42, "sha1", "main")

	cases := map[string]func(r *http.Request){
		"missing":      func(r *http.Request) { r.Header.Del("X-Hub-Signature-256") },
		"empty":        func(r *http.Request) { r.Header.Set("X-Hub-Signature-256", "") },
		"wrong secret": func(r *http.Request) { r.Header.Set("X-Hub-Signature-256", sign([]byte("not-the-secret"), body)) },
		"no prefix": func(r *http.Request) {
			r.Header.Set("X-Hub-Signature-256", strings.TrimPrefix(sign([]byte(secret), body), "sha256="))
		},
		"other body": func(r *http.Request) { r.Header.Set("X-Hub-Signature-256", sign([]byte(secret), []byte("{}"))) },
	}
	for name, mutate := range cases {
		req := httptest.NewRequest(http.MethodPost, "/api/v1/webhooks/github/web", strings.NewReader(string(body)))
		req.Header.Set("X-GitHub-Event", "pull_request")
		req.Header.Set("X-Hub-Signature-256", sign([]byte(secret), body))
		mutate(req)
		w := httptest.NewRecorder()
		rt.Handler().ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s: status = %d, want 401", name, w.Code)
		}
	}
	if len(builder.calls) != 0 {
		t.Fatalf("builder ran %d times for unsigned deliveries, want 0", len(builder.calls))
	}
	rows, err := db.ListPreviewEnvironmentsByApp(context.Background(), "web")
	if err != nil || len(rows) != 0 {
		t.Fatalf("preview rows = %d, err = %v, want none", len(rows), err)
	}
	if _, err := db.GetDesiredService(context.Background(), "web-pr-42"); err == nil {
		t.Fatal("a preview service exists after unsigned deliveries")
	}
}

func TestPreviewWebhook_ForkDetectionBypassAttemptsAreHeld(t *testing.T) {
	deleted, _ := json.Marshal(map[string]any{
		"action": "opened", "number": 42,
		"pull_request": map[string]any{
			"head": map[string]any{"ref": "feature-x", "sha": "sha1", "repo": nil},
			"base": map[string]any{"ref": "main", "repo": map[string]any{"full_name": "org/web"}},
		},
	})
	cases := map[string][]byte{
		"other owner same name": githubPullRequestBodyFrom("opened", 42, "sha1", "main", "mallory/web"),
		"same owner other name": githubPullRequestBodyFrom("opened", 42, "sha1", "main", "org/web2"),
		"prefix lookalike":      githubPullRequestBodyFrom("opened", 42, "sha1", "main", "org/web/x"),
		"trailing space":        githubPullRequestBodyFrom("opened", 42, "sha1", "main", "org/web "),
		"empty head repo":       githubPullRequestBodyFrom("opened", 42, "sha1", "main", ""),
		"deleted head repo":     deleted,
		"unicode lookalike":     githubPullRequestBodyFrom("opened", 42, "sha1", "main", "оrg/web"),
	}
	for name, body := range cases {
		rt, db, secret, builder := setUpPreviewApp(t)
		seedProdSecrets(t, db)
		rec := sendPullRequestWebhook(rt, secret, body)
		if len(builder.calls) != 0 {
			t.Errorf("%s: built %d times, want held for approval (status %d)", name, len(builder.calls), rec.Code)
		}
	}
}

func TestPreviewWebhook_CaseDifferentOwnerIsTheSameRepo(t *testing.T) {
	// GitHub owner and repo names are case insensitive, so this is not a fork.
	rt, _, secret, builder := setUpPreviewApp(t)
	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("opened", 42, "sha1", "main", "ORG/Web"))
	if len(builder.calls) != 1 {
		t.Fatalf("builds = %d, want 1 for a case different head of the same repository", len(builder.calls))
	}
}

func TestPreviewWebhook_SameRepoPreviewThenForkPushNeverDeploysForkCode(t *testing.T) {
	rt, _, secret, builder := setUpPreviewApp(t)
	sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 5, "sha1", "main"))
	if len(builder.calls) != 1 {
		t.Fatalf("setup builds = %d, want 1", len(builder.calls))
	}
	// Same PR number, now claiming a fork head: must not build with inherited env.
	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("synchronize", 5, "sha2", "main", "mallory/web"))
	if len(builder.calls) != 1 {
		t.Fatalf("a synchronize from a fork head built %d times, want it held", len(builder.calls))
	}
}

func TestPreviewWebhook_EditedPullRequestDoesNotDeploy(t *testing.T) {
	rt, _, secret, builder := setUpPreviewApp(t)
	sendPullRequestWebhook(rt, secret, githubPullRequestBodyFrom("edited", 42, "sha1", "main", "mallory/web"))
	if len(builder.calls) != 0 {
		t.Fatalf("an edited event built %d times, want 0", len(builder.calls))
	}
}

// gatedPreviewFixture is a preview app with a preview domain and the basic auth gate switched on.
func gatedPreviewFixture(t *testing.T, username string) (*lifecycleFixture, *secrets.Manager) {
	t.Helper()
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
	withPreviewSecrets(t, f.rt)
	mgr, ok := f.rt.secrets.(*secrets.Manager)
	if !ok {
		t.Fatalf("secrets = %T, want *secrets.Manager", f.rt.secrets)
	}
	f.rt.domainBasicAuthSecrets = mgr
	if err := f.db.SavePreviewAppSettings(context.Background(), store.PreviewAppSettings{AppName: "web", GateBasicAuth: true, GateUsername: username}); err != nil {
		t.Fatalf("save preview settings: %v", err)
	}
	return f, mgr
}

func assertGateFailedClosed(t *testing.T, f *lifecycleFixture) {
	t.Helper()
	ctx := context.Background()
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil {
		t.Fatalf("get preview: %v", err)
	}
	if p.Status != store.PreviewStatusFailed || !strings.Contains(p.StatusReason, "preview gate could not be applied") {
		t.Fatalf("preview = %s %q, want failed with the gate reason", p.Status, p.StatusReason)
	}
	if p.Domain != "" {
		t.Errorf("failed preview kept domain %q", p.Domain)
	}
	if _, err := f.db.GetDesiredService(ctx, p.PreviewAppID); err == nil {
		t.Error("the preview service is still desired, so it could be routed")
	}
}

func TestPreviewGate_OnAndNotApplicableFailsClosed(t *testing.T) {
	t.Run("username missing", func(t *testing.T) {
		f, mgr := gatedPreviewFixture(t, "")
		if err := mgr.SetValue(context.Background(), previewGateSecretPrefix+"web", previewGateSecretKey, "pw-for-test"); err != nil {
			t.Fatal(err)
		}
		f.send("opened", 9, "sha1")
		assertGateFailedClosed(t, f)
	})
	t.Run("no master key", func(t *testing.T) {
		f, _ := gatedPreviewFixture(t, "reviewer")
		f.rt.secrets = nil
		f.send("opened", 9, "sha1")
		assertGateFailedClosed(t, f)
	})
}

func TestPreviewGate_RerunAfterFixingCredentialsPublishes(t *testing.T) {
	f, mgr := gatedPreviewFixture(t, "reviewer")
	ctx := context.Background()
	f.rt.secrets = nil
	f.send("opened", 9, "sha1")
	assertGateFailedClosed(t, f)

	f.rt.secrets = mgr
	f.send("synchronize", 9, "sha2")
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 9)
	if err != nil || p.Status != store.PreviewStatusActive || p.Domain == "" {
		t.Fatalf("preview = %+v err %v, want active with a domain after the fix", p, err)
	}
	if auth, found, err := f.db.GetDomainBasicAuth(ctx, p.Domain); err != nil || !found || auth.Username != "reviewer" {
		t.Fatalf("gate row = %+v found %v err %v, want reviewer", auth, found, err)
	}
}

func TestPreviewGate_OffPublishesWithoutGate(t *testing.T) {
	f := previewDomainFixture(t)
	setPreviewSetting(t, f, runtimesettings.KeyPreviewsDomain, `"`+previewTestDomain+`"`)
	if err := f.db.SavePreviewAppSettings(context.Background(), store.PreviewAppSettings{AppName: "web", GateBasicAuth: false}); err != nil {
		t.Fatal(err)
	}
	f.send("opened", 9, "sha1")
	p, err := f.db.GetPreviewEnvironmentByAppAndPR(context.Background(), "web", 9)
	if err != nil || p.Status != store.PreviewStatusActive || p.Domain == "" {
		t.Fatalf("preview = %+v err %v, want active with a domain", p, err)
	}
	if _, found, _ := f.db.GetDomainBasicAuth(context.Background(), p.Domain); found {
		t.Error("gate row exists although the gate is off")
	}
}
