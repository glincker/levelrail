package api

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

const pushMain = "refs/heads/main:refs/heads/main"

func seedPushStack(t *testing.T, e *pushEnv) {
	t.Helper()
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodPost, "/api/v1/apps/stack/compose", "services:\n  web:\n    image: nginx:1.27\n"))
	if rec.Code != http.StatusOK {
		t.Fatalf("seed stack = %d %s", rec.Code, rec.Body.String())
	}
}

func TestGitPushCompose_DeploysPushedFile(t *testing.T) {
	e := newPushEnv(t)
	seedPushStack(t, e)
	ctx := context.Background()
	token := e.issue(t, "stack")

	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodGet, "/api/v1/apps/stack/git-remote", ""))
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"compose":true`) || strings.Contains(rec.Body.String(), token) {
		t.Fatalf("git-remote = %d %s", rec.Code, rec.Body.String())
	}

	repo, _ := pushWorkRepo(t, map[string]string{"README.md": "no compose file yet"})
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err == nil || !strings.Contains(err.Error(), "no compose file") {
		t.Fatalf("push without a compose file = %v", err)
	}
	head := pushCommit(t, repo, worktreeDir(t, repo), map[string]string{"compose.yaml": composeRepoFile}, "add worker")
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err != nil {
		t.Fatalf("push: %v", err)
	}
	members, err := e.db.ListServicesByApp(ctx, "stack")
	if err != nil || len(members) != 2 {
		t.Fatalf("members = %+v, %v", members, err)
	}
	attempts, err := e.db.ListDeployAttempts(ctx, "stack")
	if err != nil || len(attempts) != 1 {
		t.Fatalf("attempts = %+v, %v", attempts, err)
	}
	a := attempts[0]
	if a.Status != store.DeployAttemptStatusSucceeded || a.Source != store.DeployAttemptSourceGitPush || a.CommitSHA != head.String() || a.Branch != "main" || a.CommitMessage != "add worker" {
		t.Fatalf("attempt = %+v", a)
	}

	// A refused deploy keeps the stack and the branch, so the same push can be repeated.
	pushCommit(t, repo, worktreeDir(t, repo), map[string]string{"compose.yaml": "include: [other.yaml]\n" + composeRepoFile}, "include")
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err == nil {
		t.Fatal("a refused compose file was accepted")
	}
	if rm, err := e.db.GetGitPushRemote(ctx, "stack"); err != nil || !strings.Contains(rm.LastPushResult, "deploy failed") {
		t.Fatalf("remote = %+v, %v", rm, err)
	}
	if members, _ := e.db.ListServicesByApp(ctx, "stack"); len(members) != 2 {
		t.Fatalf("members after a refused push = %+v", members)
	}
}

// A stack made later under a removed stack's name must not accept the old token.
func TestGitPushCompose_TokenEndsWithTheStack(t *testing.T) {
	e := newPushEnv(t)
	seedPushStack(t, e)
	token := e.issue(t, "stack")
	rec := httptest.NewRecorder()
	e.rt.Handler().ServeHTTP(rec, authedRequest(t, e.cookie, http.MethodDelete, "/api/v1/apps/stack/compose", ""))
	if rec.Code >= http.StatusMultipleChoices {
		t.Fatalf("compose down = %d %s", rec.Code, rec.Body.String())
	}
	seedPushStack(t, e)
	repo, _ := pushWorkRepo(t, map[string]string{"compose.yaml": composeRepoFile})
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err == nil {
		t.Fatal("the token of a removed stack still deploys")
	}
	if members, _ := e.db.ListServicesByApp(context.Background(), "stack"); len(members) != 1 {
		t.Fatalf("members = %+v", members)
	}
}

func protectStackWeb(t *testing.T, db *store.DB) {
	t.Helper()
	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "stack-web", "prod"); err != nil {
		t.Fatal(err)
	}
}

// approveStackHold approves the only pending hold of the stack as a second user.
func approveStackHold(t *testing.T, rt *Router, db *store.DB) {
	t.Helper()
	approver := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy}).ID)
	grantApprovalStepUp(t, rt, approver, "stack")
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "stack")
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if rec := serve(rt, authedRequest(t, approver, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", "")); rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
}

// A static site keeps the app group after its last service is deleted, but the push token must still end.
func TestGitPushCompose_TokenEndsWithTheLastService(t *testing.T) {
	e := newPushEnv(t)
	seedPushStack(t, e)
	ctx := context.Background()
	token := e.issue(t, "stack")
	repo, _ := pushWorkRepo(t, map[string]string{"compose.yaml": composeRepoFile})
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err != nil {
		t.Fatalf("push: %v", err)
	}
	if err := e.db.SaveStaticSite(ctx, store.StaticSite{Name: "docs", RootDir: "/srv/docs", Owner: "stack"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.rt.deleteApp(ctx, "stack-worker"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.GetGitPushRemote(ctx, "stack"); err != nil {
		t.Fatalf("the remote went while a service was left: %v", err)
	}
	if _, err := e.rt.deleteApp(ctx, "stack-web"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.GetAppByName(ctx, "stack"); err != nil {
		t.Fatalf("the site should keep the app group: %v", err)
	}
	if _, err := e.db.GetGitPushRemote(ctx, "stack"); !errors.Is(err, store.ErrGitPushRemoteNotFound) {
		t.Fatalf("remote after the last service = %v, want not found", err)
	}
	mirror, _, release, err := e.rt.sourceCache.OpenMirror(gitPushMirrorURL("stack"))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := mirror.Reference(plumbing.NewBranchReferenceName("main"), true); !errors.Is(err, plumbing.ErrReferenceNotFound) {
		t.Fatalf("pushed branch after the last service = %v, want not found", err)
	}
}

func TestGitPushCompose_ProtectedMemberHoldsThePush(t *testing.T) {
	enableAllExperimental()
	db := openTestDB(t)
	b := &pushTestBuilder{fakeBuilder: newFakeBuilder("web:x", nil)}
	rt := NewRouter(nil, testBrand(), db, WithBuilder(b), WithSourceCache(sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)), WithDeploySafety(db, nil))
	e := newPushEnvFor(t, rt, db, loginTestSession(t, rt, db), b)
	seedPushStack(t, e)
	ctx := context.Background()
	token := e.issue(t, "stack")
	protectStackWeb(t, db)
	repo, head := pushWorkRepo(t, map[string]string{"compose.yaml": composeRepoFile})
	if err := pushTo(repo, e.remoteURL("stack"), token, pushMain); err != nil {
		t.Fatalf("a held push is not a failure: %v", err)
	}
	if members, _ := e.db.ListServicesByApp(ctx, "stack"); len(members) != 1 {
		t.Fatalf("held push changed the stack: %+v", members)
	}
	held, err := e.db.ListDeployAttempts(ctx, "stack")
	if err != nil || len(held) != 1 || held[0].Status != store.DeployAttemptStatusAwaitingApproval {
		t.Fatalf("held = %+v, %v", held, err)
	}
	if held[0].CommitSHA != head.String() {
		t.Fatalf("held commit = %s, want %s", held[0].CommitSHA, head)
	}
	if !strings.Contains(held[0].HeldRequest, `"compose_path":"compose.yaml"`) {
		t.Fatalf("the hold does not name its compose file: %s", held[0].HeldRequest)
	}
	// A path connected after the hold must not replace the approved one.
	if err := e.db.SaveGitSource(ctx, store.GitSource{ServiceName: "stack", RepoURL: "https://github.com/org/stack.git", Branch: "main", BuildType: "compose", ComposePath: "other.yaml"}); err != nil {
		t.Fatal(err)
	}
	approveStackHold(t, rt, db)
	if members, _ := e.db.ListServicesByApp(ctx, "stack"); len(members) != 2 {
		t.Fatalf("members after approval = %+v", members)
	}
}
