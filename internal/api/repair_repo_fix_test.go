package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"path"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/diagnose"
	"github.com/glincker/levelrail/internal/gitwriteback"
	"github.com/glincker/levelrail/internal/repofix"
	"github.com/glincker/levelrail/internal/store"
)

// repoFixProvider serves files from a map and remembers branches it created.
type repoFixProvider struct {
	fakeWriteProvider
	files  map[string]string
	tokens map[string]bool
	// baseLookups moves the base branch on every lookup, as a busy repository would.
	baseLookups int
	refs        map[string]bool
}

func (f *repoFixProvider) GetFile(_ context.Context, tok string, _ gitwriteback.Repo, ref, p string) (gitwriteback.File, error) {
	f.tokens[tok] = true
	f.read(ref)
	s, ok := f.files[p]
	if !ok {
		return gitwriteback.File{}, gitwriteback.ErrNotFound
	}
	return gitwriteback.File{Path: p, Content: s}, nil
}

func (f *repoFixProvider) read(ref string) {
	if f.refs == nil {
		f.refs = map[string]bool{}
	}
	f.refs[ref] = true
}

func (f *repoFixProvider) ListDir(_ context.Context, _ string, _ gitwriteback.Repo, ref, dir string) ([]gitwriteback.Entry, error) {
	f.read(ref)
	var out []gitwriteback.Entry
	for p := range f.files {
		if d := path.Dir(p); d == dir || (d == "." && dir == "") {
			out = append(out, gitwriteback.Entry{Path: p, Type: "file"})
		}
	}
	return out, nil
}

func (f *repoFixProvider) HeadCommit(_ context.Context, _ string, _ gitwriteback.Repo, ref string) (string, error) {
	if ref == "main" || ref == "next" {
		f.baseLookups++
		return fmt.Sprintf("base%d", f.baseLookups), nil
	}
	for _, c := range f.commits {
		if c.Branch == ref {
			return "abc123", nil
		}
	}
	return "", gitwriteback.ErrNotFound
}

type repoFixConnector struct{ p *repoFixProvider }

func (c repoFixConnector) connect(context.Context, string, string, bool) (gitwriteback.Provider, string, error) {
	return c.p, "not-the-apps-token", nil
}

func TestRepoFix(t *testing.T) {
	t.Parallel()
	const logText = "INJECTED-LOG-TEXT"
	ctx := context.Background()
	secrets := newFakeGitSourceSecrets()
	rt, db := newTestRouterWithGitSourceSecrets(t, secrets)
	prov := &repoFixProvider{files: map[string]string{"package.json": "{\n  \"name\": \"web\"\n}\n"}, tokens: map[string]bool{}}
	rt.gitWriteback = repoFixConnector{p: prov}
	cookie := loginTestSession(t, rt, db)
	seedApp(t, db, "web")
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git", Branch: "main", BuildType: "railpack"}); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Minute)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_bad", ServiceName: "web", Image: "web:1", CommitSHA: "c0ffee", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	msg := buildStepErrorMarker + "\nThe engine \"node\" is incompatible with this module. Expected version \">=22 " + logText + "\""
	if err := db.FinishDeployAttempt(ctx, "dep_bad", store.DeployAttemptStatusFailed, at.Add(time.Second), msg); err != nil {
		t.Fatal(err)
	}
	preview := func() repoFixResource {
		t.Helper()
		rec := serve(rt, authedRequest(t, cookie, http.MethodGet, "/api/v1/apps/web/repo-fix?deploy_id=dep_bad", ""))
		var out repoFixResource
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
			t.Fatalf("preview: %d %s", rec.Code, rec.Body.String())
		}
		return out
	}
	open := func(digest string) (int, string) {
		body := `{"deploy_id":"dep_bad","code":"` + repofix.CodeNodeVersion + `","digest":"` + digest + `"}`
		rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/repo-fix/pull-request", body))
		return rec.Code, rec.Body.String()
	}

	// No credential of its own: another app's connection must not be borrowed.
	if got := preview(); got.Reason != repoFixNoCredential || len(got.Fixes) != 0 {
		t.Fatalf("without a connection: %+v", got)
	}
	if err := secrets.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceTokenKey, "app-own-token"); err != nil {
		t.Fatal(err)
	}
	got := preview()
	if len(got.Fixes) != 1 || got.Base != "main" || got.Fixes[0].ChangedSinceDeploy || len(prov.commits) != 0 {
		t.Fatalf("preview: %+v", got)
	}
	if len(prov.tokens) != 1 || !prov.tokens["app-own-token"] {
		t.Fatalf("tokens used: %v", prov.tokens)
	}

	reviewed := got.Fixes[0].Digest
	prov.files["package.json"] = "{\n  \"name\": \"web2\"\n}\n"
	if code, body := open(reviewed); code != http.StatusConflict || len(prov.commits) != 0 {
		t.Fatalf("stale digest: %d %s", code, body)
	}
	reviewed = preview().Fixes[0].Digest
	for _, moved := range []store.GitSource{
		{RepoURL: "https://github.com/acme/other.git", Branch: "main"},
		{RepoURL: "https://github.com/acme/web.git", Branch: "next"},
	} {
		moved.ServiceName, moved.BuildType = "web", "railpack"
		if err := db.SaveGitSource(ctx, moved); err != nil {
			t.Fatal(err)
		}
		if code, body := open(reviewed); code != http.StatusConflict || len(prov.commits) != 0 {
			t.Fatalf("digest reviewed for another target, now %s %s: %d %s", moved.RepoURL, moved.Branch, code, body)
		}
	}
	if err := db.SaveGitSource(ctx, store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git", Branch: "main", BuildType: "railpack"}); err != nil {
		t.Fatal(err)
	}
	prov.refs = nil
	if code, body := open(reviewed); code != http.StatusCreated {
		t.Fatalf("open: %d %s", code, body)
	}
	c, pr := prov.commits[0], prov.prs[0]
	delete(prov.refs, "c0ffee")
	if c.BaseSHA == "" || len(prov.refs) != 1 || !prov.refs[c.BaseSHA] {
		t.Fatalf("read at %v, committed on %q, want one pinned commit", prov.refs, c.BaseSHA)
	}
	if c.Base != "main" || !strings.HasPrefix(c.Branch, "levelrail/fix-node-version-") || pr.Base != "main" || !strings.Contains(c.Changes[0].Content, `"node": "22.x"`) {
		t.Fatalf("commit %+v pr %+v", c, pr)
	}
	if strings.Contains(c.Message+c.Changes[0].Content+pr.Title+pr.Body, logText) {
		t.Fatal("log text reached the pull request")
	}
	if code, _ := open(preview().Fixes[0].Digest); code != http.StatusConflict || len(prov.commits) != 1 {
		t.Fatalf("second open: %d, %d commits", code, len(prov.commits))
	}

	prov.files["package.json"] = `{"name": "web", "k": "AKIAIOSFODNN7EXAMPLE"}` //nolint:gosec // fake credential for the scanner
	if got := preview(); got.Reason != repoFixHasSecret || len(got.Fixes) != 0 {
		t.Fatalf("file with a credential: %+v", got)
	}
}

// An allow policy on the app passes the route check, but never lends a shared git credential for a write.
func TestRepoFixSharedCredentialNeedsWriteSensitive(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	secrets := newFakeGitConnSecrets()
	own := newFakeGitSourceSecrets()
	rt, db := newGitConnTestRouter(t, secrets, WithGitSourceSecrets(own), WithGitHubAppSecrets(newFakeGitSourceSecrets()))
	prov := &repoFixProvider{files: map[string]string{}, tokens: map[string]bool{}}
	rt.gitWriteback = repoFixConnector{p: prov}
	conn := seedGitConn(t, db, secrets, gitProviderGitHub, "github.com", "ann", true)
	seedApp(t, db, "web")
	seedBoundTestToken(t, db, "tok_low", "plain-low", AbilityRead)
	seedBoundTestToken(t, db, "tok_high", "plain-high", AbilityRead, AbilityWriteSensitive)
	repo := gitwriteback.Repo{Owner: "acme", Name: "web"}
	src := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/acme/web.git", Branch: "main", BuildType: "railpack", AppAuth: true}
	credential := func(token string, write bool) (gitWriteCredential, error) {
		t.Helper()
		if err := db.SaveGitSourceWithAppAuth(ctx, src, src.AppAuth); err != nil {
			t.Fatal(err)
		}
		if err := db.SetGitSourceConnection(ctx, src.ServiceName, src.ConnectionID); err != nil {
			t.Fatal(err)
		}
		cred, _, err := rt.repoFixCredential(bearerRequest(http.MethodPost, "/", "", token), src, repoFixTarget{instance: defaultGitHubInstance, repo: repo}, write)
		return cred, err
	}

	if _, err := credential("plain-low", true); !errors.Is(err, errRepoFixSharedWrite) {
		t.Fatalf("github app write without the ability: %v", err)
	}
	src.ConnectionID = conn.ID
	if _, err := credential("plain-low", true); !errors.Is(err, errRepoFixSharedWrite) {
		t.Fatalf("connection write without the ability: %v", err)
	}
	if cred, err := credential("plain-high", true); err != nil || cred.via != "git_connection" {
		t.Fatalf("connection write with the ability: %q %v", cred.via, err)
	}
	if cred, err := credential("plain-low", false); err != nil || cred.via != "git_connection" {
		t.Fatalf("preview: %q %v", cred.via, err)
	}

	// Through the route: the policy lets the member in, the shared connection still refuses.
	at := time.Now().Add(-time.Minute)
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{ID: "dep_bad", ServiceName: "web", Image: "web:1", Source: store.DeployAttemptSourceImage, Status: store.DeployAttemptStatusRunning, StartedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.FinishDeployAttempt(ctx, "dep_bad", store.DeployAttemptStatusFailed, at.Add(time.Second), buildStepErrorMarker+"\nThe engine \"node\" is incompatible with this module. Expected version \">=22\""); err != nil {
		t.Fatal(err)
	}
	member := storeUserWithAbilitiesForTest(t, db, "member@example.com", []string{AbilityRead})
	if err := db.SavePolicy(ctx, store.Policy{ID: "pol_web", Name: "web", Document: `{"Statement":[{"Effect":"Allow","Action":["write:sensitive"],"Resource":["app:web"]}]}`}); err != nil {
		t.Fatal(err)
	}
	if err := db.AttachPolicy(ctx, "att_web", "pol_web", store.PrincipalTypeUser, member.ID); err != nil {
		t.Fatal(err)
	}
	rec := serve(rt, authedRequest(t, sessionCookieForTest(t, rt, member.ID), http.MethodPost, "/api/v1/apps/web/repo-fix/pull-request", `{"deploy_id":"dep_bad","code":"node_version","digest":"d"}`))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "shared git connection") || len(prov.commits) != 0 {
		t.Fatalf("open through a policy: %d %s", rec.Code, rec.Body.String())
	}

	// The app's own token is not shared, so the route check alone decides.
	if err := own.SetValue(ctx, store.GitSourceSecretsKey("web"), gitSourceTokenKey, "app-own-token"); err != nil {
		t.Fatal(err)
	}
	if cred, err := credential("plain-low", true); err != nil || cred.via != "app_token" {
		t.Fatalf("own token: %q %v", cred.via, err)
	}
}

func TestRepoFixEvidenceCarriesNoLogText(t *testing.T) {
	t.Parallel()
	in := diagnose.Input{RecentLogLines: []string{
		`The engine "node" is incompatible with this module. Expected version ">=22 $(curl evil)". Got "18.0.0"`,
		"Railpack could not determine how to build the app.",
	}}
	ev := repoFixEvidence(in, diagnose.Analyze(in), nil)
	if ev != (repofix.Evidence{NodeMajor: 22, NoBuildPlan: true}) {
		t.Fatalf("evidence: %+v", ev)
	}
}
