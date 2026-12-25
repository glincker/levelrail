package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/githubapp"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// staticPreviewBuilder publishes a one-file tree under <root>/<service>/<sha>
// and saves its site row, the same effect deploy.Pipeline has for a static app.
type staticPreviewBuilder struct {
	db    *store.DB
	root  string
	calls []deploy.Request
}

func (b *staticPreviewBuilder) Deploy(ctx context.Context, req deploy.Request, _ func(build.ProgressEvent)) (string, error) {
	b.calls = append(b.calls, req)
	dir := filepath.Join(b.root, req.ServiceName, req.CommitSHA)
	if err := os.MkdirAll(dir, 0o750); err != nil { //nolint:gosec // temp dir in a test
		return "", err
	}
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(req.CommitSHA), 0o600); err != nil { //nolint:gosec // temp dir in a test
		return "", err
	}
	return dir, b.db.SaveStaticSite(ctx, store.StaticSite{Name: req.ServiceName, Domains: req.Service.Domains, RootDir: dir, Owner: req.AppID})
}

func (b *staticPreviewBuilder) DeploySpec(context.Context, deploy.MultiRequest, func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	return nil, nil
}

// setUpStaticPreviewApp seeds a live static site "web" (row plus files) and a
// source whose previews are enabled and report to a fake GitHub client.
func setUpStaticPreviewApp(t *testing.T) (rt *Router, db *store.DB, secret string, builder *staticPreviewBuilder, gh *fakeGitHubAppClient, mainDir string) {
	t.Helper()
	githubSecrets := newFakeGitHubAppSecrets()
	gh = &fakeGitHubAppClient{mintToken: githubapp.InstallationToken{Token: "ghs_installtoken"}}
	rt, db = newTestRouterWithGitHubAndGitSource(t, githubSecrets, gh, newFakeGitSourceSecrets())
	cookie := loginTestSession(t, rt, db)
	seedInstalledGitHubApp(t, db, githubSecrets)
	seedApp(t, db, "web")

	created := connectGitSource(t, rt, cookie, `{"repo_url":"https://github.com/org/web.git","branch":"main","build_type":"static"}`)
	setPreviewEnabled(t, rt, cookie)
	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPut, "/api/v1/apps/web/preview-settings", `{"post_pr_comments":true}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("set post_pr_comments: status = %d, body = %s", rec.Code, rec.Body.String())
	}

	root := t.TempDir()
	mainDir = filepath.Join(root, "web", "live1")
	if err := os.MkdirAll(mainDir, 0o750); err != nil {
		t.Fatalf("mkdir main site: %v", err)
	}
	if err := os.WriteFile(filepath.Join(mainDir, "index.html"), []byte("live"), 0o600); err != nil {
		t.Fatalf("write main site: %v", err)
	}
	if err := db.SaveStaticSite(context.Background(), store.StaticSite{Name: "web", RootDir: mainDir}); err != nil {
		t.Fatalf("seed main site: %v", err)
	}

	builder = &staticPreviewBuilder{db: db, root: root}
	rt.builder = builder
	rt.staticRootDir = root
	rt.gitSourceFetch = newFakeGitSourceFetch(&[]fakeGitSourceFetchCall{}, t.TempDir(), new(bool), nil)
	return rt, db, created.WebhookSecret, builder, gh, mainDir
}

func assertMainSiteIntact(t *testing.T, db *store.DB, mainDir string) {
	t.Helper()
	site, err := db.GetStaticSite(context.Background(), "web")
	if err != nil || site.RootDir != mainDir {
		t.Fatalf("main site = %+v, err %v; want root %q untouched", site, err, mainDir)
	}
	if got, err := os.ReadFile(filepath.Join(mainDir, "index.html")); err != nil || string(got) != "live" { //nolint:gosec // temp dir in a test
		t.Fatalf("main site file = %q, err %v; want it untouched", got, err)
	}
}

func TestStaticPreview_PublishesSeparateRelease(t *testing.T) {
	rt, db, secret, builder, gh, mainDir := setUpStaticPreviewApp(t)
	ctx := context.Background()

	rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}

	if len(builder.calls) != 1 {
		t.Fatalf("Deploy called %d times, want 1", len(builder.calls))
	}
	call := builder.calls[0]
	if call.ServiceName != "web-pr-42" || call.CommitSHA != "sha1" || !call.Preview || call.Service.Build.Type != spec.BuildStatic {
		t.Fatalf("deploy request = %+v, want a static preview build of sha1 as web-pr-42", call)
	}
	if _, err := db.GetStaticSite(ctx, "web-pr-42"); err != nil {
		t.Fatalf("preview site not saved: %v", err)
	}
	if _, err := db.GetDesiredService(ctx, "web-pr-42"); err == nil {
		t.Fatal("a static preview must not create a service row")
	}
	assertMainSiteIntact(t, db, mainDir)

	preview, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil || preview.Status != store.PreviewStatusActive {
		t.Fatalf("preview = %+v, err %v; want active", preview, err)
	}
	if len(gh.statusCalls) != 2 || gh.statusCalls[0].state != githubapp.CommitStatusPending || gh.statusCalls[1].state != githubapp.CommitStatusSuccess {
		t.Fatalf("commit statuses = %+v, want pending then success", gh.statusCalls)
	}
	if len(gh.commentCalls) != 1 || gh.commentCalls[0].number != 42 {
		t.Fatalf("comment calls = %+v, want one on pr 42", gh.commentCalls)
	}
}

func TestStaticPreview_OrphanSweepKeepsPreview(t *testing.T) {
	rt, db, secret, _, _, _ := setUpStaticPreviewApp(t)
	ctx := context.Background()
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	rt.staticOrphanGrace = time.Nanosecond
	time.Sleep(5 * time.Millisecond)

	removed, err := rt.SweepOrphanStaticSites(ctx)
	if err != nil || len(removed) != 0 {
		t.Fatalf("orphan sweep removed %v, err %v; want nothing", removed, err)
	}
	if _, err := db.GetStaticSite(ctx, "web-pr-42"); err != nil {
		t.Fatalf("preview site gone after orphan sweep: %v", err)
	}
}

func TestStaticPreview_ContainerAppUnchanged(t *testing.T) {
	rt, db, secret, builder := setUpPreviewApp(t)

	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if len(builder.calls) != 1 || builder.calls[0].Service.Build.Type == spec.BuildStatic {
		t.Fatalf("calls = %+v, want one non-static deploy", builder.calls)
	}
	if _, err := db.GetDesiredService(context.Background(), "web-pr-42"); err != nil {
		t.Fatalf("container preview service missing: %v", err)
	}
	if _, err := db.GetStaticSite(context.Background(), "web-pr-42"); err == nil {
		t.Fatal("a container preview must not create a static site")
	}
}

func TestStaticPreview_TeardownRemovesOnlyPreviewFiles(t *testing.T) {
	rt, db, secret, builder, _, mainDir := setUpStaticPreviewApp(t)
	ctx := context.Background()
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	other := filepath.Join(builder.root, "web-pr-7", "sha9")
	if err := os.MkdirAll(other, 0o750); err != nil {
		t.Fatalf("mkdir other preview: %v", err)
	}
	previewTree := filepath.Join(builder.root, "web-pr-42")

	closed := githubPullRequestBody("closed", 42, "sha1", "main")
	for i := 0; i < 2; i++ {
		if rec := sendPullRequestWebhook(rt, secret, closed); rec.Code != http.StatusOK {
			t.Fatalf("closed #%d: status = %d, body = %s", i+1, rec.Code, rec.Body.String())
		}
	}

	if _, err := os.Lstat(previewTree); !os.IsNotExist(err) {
		t.Fatalf("preview files still present, err = %v", err)
	}
	if _, err := db.GetStaticSite(ctx, "web-pr-42"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("preview site row still present, err = %v", err)
	}
	if _, err := os.Lstat(other); err != nil {
		t.Fatalf("another preview's files were removed: %v", err)
	}
	assertMainSiteIntact(t, db, mainDir)
}

func TestStaticPreview_SweepRemovesStalePreview(t *testing.T) {
	rt, db, secret, builder, _, mainDir := setUpStaticPreviewApp(t)
	ctx := context.Background()
	rt.previewTTL = time.Hour
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("opened: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	preview, err := db.GetPreviewEnvironmentByAppAndPR(ctx, "web", 42)
	if err != nil {
		t.Fatalf("load preview: %v", err)
	}
	preview.UpdatedAt = time.Now().UTC().Add(-2 * time.Hour).Format(time.RFC3339Nano)
	if err := db.UpdatePreviewEnvironment(ctx, *preview); err != nil {
		t.Fatalf("backdate preview: %v", err)
	}

	swept, err := rt.SweepStalePreviewEnvironments(ctx)
	if err != nil || swept != 1 {
		t.Fatalf("swept = %d, err %v; want 1", swept, err)
	}
	if _, err := os.Lstat(filepath.Join(builder.root, "web-pr-42")); !os.IsNotExist(err) {
		t.Fatalf("preview files still present after sweep, err = %v", err)
	}
	if _, err := db.GetStaticSite(ctx, "web-pr-42"); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("preview site row still present after sweep, err = %v", err)
	}
	assertMainSiteIntact(t, db, mainDir)
}

func TestStaticPreview_TeardownIgnoresNonPreviewName(t *testing.T) {
	rt, db, _, _, _, mainDir := setUpStaticPreviewApp(t)

	if failed := rt.teardownPreviewStatic(context.Background(), "web"); len(failed) != 0 {
		t.Fatalf("teardownPreviewStatic(web) failed = %v", failed)
	}
	assertMainSiteIntact(t, db, mainDir)
}

func TestStaticPreview_GateCreatesRowAndFailsClosed(t *testing.T) {
	rt, db, _, _, _, _ := setUpStaticPreviewApp(t)
	withPreviewSecrets(t, rt)
	mgr, ok := rt.secrets.(*secrets.Manager)
	if !ok {
		t.Fatalf("secrets = %T, want *secrets.Manager", rt.secrets)
	}
	rt.domainBasicAuthSecrets = mgr
	ctx := context.Background()
	const domain = "pr-42.web.example.com"
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web-pr-42", Domains: []string{domain}, RootDir: t.TempDir()}); err != nil {
		t.Fatalf("seed static site domain owner: %v", err)
	}
	s := store.PreviewAppSettings{GateBasicAuth: true, GateUsername: "reviewer"}

	// No master key: the gate cannot be created, so the preview must not publish.
	rt.secrets = nil
	notes, err := rt.finishStaticPreviewExposure(ctx, "web", "web-pr-42", domain, s)
	if err == nil {
		t.Fatalf("notes = %v, err nil; want an error when the gate cannot be created", notes)
	}
	if _, found, _ := db.GetDomainBasicAuth(ctx, domain); found {
		t.Fatal("gate row exists after a failed gate creation")
	}

	rt.secrets = mgr
	if err := mgr.SetValue(ctx, previewGateSecretPrefix+"web", previewGateSecretKey, "pw-for-test"); err != nil {
		t.Fatalf("store gate password: %v", err)
	}
	notes, err = rt.finishStaticPreviewExposure(ctx, "web", "web-pr-42", domain, s)
	if err != nil {
		t.Fatalf("finishStaticPreviewExposure() error = %v", err)
	}
	for _, n := range notes {
		if strings.Contains(n, "not enforced") {
			t.Fatalf("note %q must not be reported once the gate is enforced", n)
		}
	}
	auth, found, err := db.GetDomainBasicAuth(ctx, domain)
	if err != nil || !found || auth.Username != "reviewer" {
		t.Fatalf("gate row = %+v, found %v, err %v; want reviewer", auth, found, err)
	}
}

func TestStaticPreview_TeardownRemovesGateRowAndSecret(t *testing.T) {
	rt, db, _, _, _, _ := setUpStaticPreviewApp(t)
	withPreviewSecrets(t, rt)
	mgr, ok := rt.secrets.(*secrets.Manager)
	if !ok {
		t.Fatalf("secrets = %T, want *secrets.Manager", rt.secrets)
	}
	rt.domainBasicAuthSecrets = mgr
	ctx := context.Background()
	const domain = "pr-42.web.example.com"
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web-pr-42", Domains: []string{domain}, RootDir: t.TempDir()}); err != nil {
		t.Fatalf("seed static site: %v", err)
	}
	if err := mgr.SetValue(ctx, store.DomainBasicAuthSecretsKey(domain), store.DomainBasicAuthPasswordEnvKey, "pw-for-test"); err != nil {
		t.Fatalf("store gate password: %v", err)
	}
	if err := db.SetDomainBasicAuth(ctx, domain, "reviewer"); err != nil {
		t.Fatalf("create gate row: %v", err)
	}

	if failed := rt.teardownPreviewStatic(ctx, "web-pr-42"); len(failed) != 0 {
		t.Fatalf("teardownPreviewStatic failed = %v", failed)
	}
	if _, found, err := db.GetDomainBasicAuth(ctx, domain); err != nil || found {
		t.Fatalf("gate row found = %v, err %v; want removed", found, err)
	}
	if has, err := mgr.Exists(ctx, store.DomainBasicAuthSecretsKey(domain), store.DomainBasicAuthPasswordEnvKey); err != nil || has {
		t.Fatalf("gate password exists = %v, err %v; want removed", has, err)
	}
}

// gateProbeBuilder records whether the gate row and its secret exist at Deploy time.
type gateProbeBuilder struct {
	inner   *staticPreviewBuilder
	check   func() (row, secret bool)
	row     bool
	secret  bool
	deploys int
	failErr error
}

func (b *gateProbeBuilder) Deploy(ctx context.Context, req deploy.Request, p func(build.ProgressEvent)) (string, error) {
	b.deploys++
	b.row, b.secret = b.check()
	if b.failErr != nil {
		return "", b.failErr
	}
	return b.inner.Deploy(ctx, req, p)
}

func (b *gateProbeBuilder) DeploySpec(ctx context.Context, r deploy.MultiRequest, p func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	return b.inner.DeploySpec(ctx, r, p)
}

func setUpGatedDeploy(t *testing.T, failErr error) (rt *Router, db *store.DB, probe *gateProbeBuilder, domain string) {
	t.Helper()
	rt, db, _, builder, _, _ := setUpStaticPreviewApp(t)
	withPreviewSecrets(t, rt)
	mgr, ok := rt.secrets.(*secrets.Manager)
	if !ok {
		t.Fatalf("secrets = %T, want *secrets.Manager", rt.secrets)
	}
	rt.domainBasicAuthSecrets = mgr
	ctx := context.Background()
	domain = "pr-7.web.example.com"
	if err := mgr.SetValue(ctx, previewGateSecretPrefix+"web", previewGateSecretKey, "pw-for-test"); err != nil {
		t.Fatalf("store gate password: %v", err)
	}
	probe = &gateProbeBuilder{inner: builder, failErr: failErr}
	probe.check = func() (bool, bool) {
		_, row, _ := db.GetDomainBasicAuth(ctx, domain)
		has, _ := mgr.Exists(ctx, store.DomainBasicAuthSecretsKey(domain), store.DomainBasicAuthPasswordEnvKey)
		return row, has
	}
	rt.builder = probe
	return rt, db, probe, domain
}

func TestStaticPreview_GateExistsBeforeDeploy(t *testing.T) {
	rt, db, probe, domain := setUpGatedDeploy(t, nil)
	ctx := context.Background()
	// A redeploy: the preview already owns the domain, so the gate can be written first.
	if err := db.SaveStaticSite(ctx, store.StaticSite{Name: "web-pr-7", Domains: []string{domain}, RootDir: t.TempDir()}); err != nil {
		t.Fatalf("seed owner: %v", err)
	}
	s := store.PreviewAppSettings{GateBasicAuth: true, GateUsername: "reviewer"}
	gs := store.GitSource{ServiceName: "web", BuildType: spec.BuildStatic}

	if _, _, err := rt.deployPreviewStatic(ctx, "web", "web-pr-7", gs, t.TempDir(), "sha7", domain, s); err != nil {
		t.Fatalf("deployPreviewStatic() error = %v", err)
	}
	if probe.deploys != 1 || !probe.row || !probe.secret {
		t.Fatalf("at deploy: deploys=%d row=%v secret=%v; want the gate row and secret written first", probe.deploys, probe.row, probe.secret)
	}
}

func TestStaticPreview_FirstDeployWithoutOwnerStillDeploysAndFailureLeavesNoGate(t *testing.T) {
	rt, db, probe, domain := setUpGatedDeploy(t, errors.New("build failed"))
	s := store.PreviewAppSettings{GateBasicAuth: true, GateUsername: "reviewer"}
	gs := store.GitSource{ServiceName: "web", BuildType: spec.BuildStatic}
	ctx := context.Background()

	_, _, err := rt.deployPreviewStatic(ctx, "web", "web-pr-7", gs, t.TempDir(), "sha7", domain, s)
	if err == nil || !strings.Contains(err.Error(), "build failed") {
		t.Fatalf("error = %v, want the deploy failure (not a gate error)", err)
	}
	if probe.deploys != 1 {
		t.Fatalf("deploys = %d, want Deploy reached on a first deploy", probe.deploys)
	}
	if _, found, _ := db.GetDomainBasicAuth(ctx, domain); found {
		t.Fatal("gate row left behind after a failed deploy")
	}
}

func TestStaticPreview_FirstDeployIsGatedBeforeReturn(t *testing.T) {
	rt, db, probe, domain := setUpGatedDeploy(t, nil)
	ctx := context.Background()
	s := store.PreviewAppSettings{GateBasicAuth: true, GateUsername: "reviewer"}
	gs := store.GitSource{ServiceName: "web", BuildType: spec.BuildStatic}

	if _, _, err := rt.deployPreviewStatic(ctx, "web", "web-pr-7", gs, t.TempDir(), "sha7", domain, s); err != nil {
		t.Fatalf("deployPreviewStatic() error = %v", err)
	}
	if probe.row {
		t.Fatal("gate row existed before the first claim; the claim cannot precede Deploy")
	}
	if _, found, err := db.GetDomainBasicAuth(ctx, domain); err != nil || !found {
		t.Fatalf("gate row found = %v, err %v; want gated before the reconciler is nudged", found, err)
	}
}

func TestStaticPreview_InheritsSitePassword(t *testing.T) {
	rt, db, secret, _, _, _ := setUpStaticPreviewApp(t)
	ctx := context.Background()
	if err := db.SetStaticSitePasswordHash(ctx, "web", "$2a$10$parenthashparenthashparenthashparenthashparenthashpa"); err != nil {
		t.Fatalf("gate parent: %v", err)
	}
	if rec := sendPullRequestWebhook(rt, secret, githubPullRequestBody("opened", 42, "sha1", "main")); rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	got, err := db.GetStaticSitePasswordHash(ctx, "web-pr-42")
	if err != nil || got == "" {
		t.Fatalf("preview hash = %q, err %v; want the parent's hash", got, err)
	}
}
