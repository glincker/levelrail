package api

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5/plumbing"

	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/store"
)

type pinnedHoldEnv struct {
	rt       *Router
	db       *store.DB
	approver *http.Cookie
	fetches  []fakeGitSourceFetchCall
	head     string
}

func newPinnedHoldEnv(t *testing.T, head string) *pinnedHoldEnv {
	t.Helper()
	e := &pinnedHoldEnv{head: head}
	e.db = openTestDB(t)
	b := newFakeBuilder("web:x", nil)
	e.rt = NewRouter(slog.New(slog.NewTextHandler(discardWriter{}, nil)), testBrand(), e.db, WithDeploySafety(e.db, nil), WithBuilder(b))
	seedProtectedDeployFixture(t, e.db)
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", BuildType: "dockerfile"}
	if err := e.db.SaveGitSource(context.Background(), gs); err != nil {
		t.Fatal(err)
	}
	e.rt.gitSourceSecrets = newFakeGitSourceSecrets()
	e.rt.gitSourceFetch = newFakeGitSourceFetch(&e.fetches, t.TempDir(), new(bool), nil)
	e.rt.resolveBranchSHA = func(context.Context, string, string, string) (string, error) { return e.head, nil }
	user := storeUserWithAbilitiesForTest(t, e.db, "approver@example.com", []string{AbilityRead, AbilityDeploy})
	e.approver = sessionCookieForTest(t, e.rt, user.ID)
	grantApprovalStepUp(t, e.rt, e.approver, "web")
	return e
}

func (e *pinnedHoldEnv) approveOnly(t *testing.T) {
	t.Helper()
	pending, err := e.db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v; want one", pending, err)
	}
	if rec := serve(e.rt, authedRequest(t, e.approver, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", "")); rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
}

// The trigger args reach the approved build sealed, plain without a master key, or plain from an older
// row, and no form of them stays on the finished attempt.
func TestHeldBuildHookReplaysTriggeredCommitWithArgs(t *testing.T) {
	const body = "held-build-arg-value"
	for _, mode := range []string{"sealed", "no master key", "row from an older version"} {
		t.Run(mode, func(t *testing.T) {
			first, moved := strings.Repeat("1", 40), strings.Repeat("2", 40)
			ctx := context.Background()
			e := newPinnedHoldEnv(t, first)
			mk, err := secrets.GenerateMasterKey()
			if err != nil {
				t.Fatal(err)
			}
			keyed := secrets.NewManager(e.db, mk)
			e.rt.secrets = nil
			if mode == "sealed" {
				e.rt.secrets = keyed
			}
			hook := store.BuildHook{ID: "bh_1", ServiceName: "web", Name: "cms", Branch: "main"}
			res := e.rt.executeBuildHook(ctx, hook, buildHookPayload{Title: "post one", Body: body})
			if !strings.HasPrefix(res, "held: ") {
				t.Fatalf("hook result = %q, want held", res)
			}
			if mode == "row from an older version" {
				e.rt.secrets = keyed
			}
			held := heldAttempts(t, e.db)
			if len(held) != 1 || strings.Contains(held[0].HeldRequest, body) != (mode != "sealed") {
				t.Fatalf("held = %d rows, want one with the args plain only when not sealed", len(held))
			}
			// A restart must keep the args of a row that will replay.
			if _, err := e.db.RecoverInterruptedDeployAttempts(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
			e.head = moved
			e.approveOnly(t)
			if len(e.fetches) != 1 || e.fetches[0].sha != first {
				t.Fatalf("fetches = %+v, want the commit seen at hold time %s", e.fetches, first)
			}
			b, _ := e.rt.builder.(*fakeBuilder)
			b.mu.Lock()
			args := b.lastReq.Service.Build.Args
			b.mu.Unlock()
			if args[buildHookArgTitle] != "post one" || args[buildHookArgBody] != body || args[buildHookArgBranch] != "main" || args[buildHookArgHook] != "cms" {
				t.Fatalf("build args = %v, want the trigger args", args)
			}
			done, err := e.db.GetDeployAttempt(ctx, held[0].ID)
			if err != nil || strings.Contains(done.HeldRequest, "build_args") || !strings.Contains(done.HeldRequest, first) {
				t.Fatalf("finished request err %v, want only the build args gone", err)
			}
			// Older versions left the args on finished rows; the boot recovery clears those.
			if _, err := e.db.ExecContext(ctx, `UPDATE deploy_attempts SET held_request = ? WHERE id = ?`, held[0].HeldRequest, done.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.RecoverInterruptedDeployAttempts(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
			old, err := e.db.GetDeployAttempt(ctx, done.ID)
			if err != nil || strings.Contains(old.HeldRequest, body) {
				t.Fatalf("old finished row still has the plain args or failed to load: %v", err)
			}
		})
	}
}

func TestHeldReleaseTagReplaysTagCommit(t *testing.T) {
	tagSHA := strings.Repeat("3", 40)
	e := newPinnedHoldEnv(t, strings.Repeat("4", 40))
	prev := resolveTagSHA
	resolveTagSHA = func(context.Context, string, string, string) (string, error) { return tagSHA, nil }
	t.Cleanup(func() { resolveTagSHA = prev })
	gs := store.GitSource{ServiceName: "web", RepoURL: "https://github.com/org/web.git", Branch: "main", TriggerMode: "release"}
	status, _ := e.rt.processGitHubReleaseWebhookEvent(context.Background(), "web", gs, []byte(`{"action":"published","release":{"tag_name":"v1"}}`))
	if status != http.StatusAccepted {
		t.Fatalf("release status = %d", status)
	}
	e.approveOnly(t)
	if len(e.fetches) != 1 || e.fetches[0].sha != tagSHA {
		t.Fatalf("fetches = %+v, want tag commit %s", e.fetches, tagSHA)
	}
}

func TestPolledHeadOnProtectedAppIsHeldAtSeenCommit(t *testing.T) {
	first, second, moved := strings.Repeat("5", 40), strings.Repeat("6", 40), strings.Repeat("7", 40)
	e := newPinnedHoldEnv(t, first)
	ctx := context.Background()
	gs, err := e.db.GetGitSource(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	if err := e.rt.handlePolledHead(ctx, "web", *gs, first); err != nil {
		t.Fatal(err)
	}
	if err := e.rt.handlePolledHead(ctx, "web", *gs, second); err != nil {
		t.Fatal(err)
	}
	attempts := heldAttempts(t, e.db)
	if len(attempts) != 1 || attempts[0].Status != store.DeployAttemptStatusAwaitingApproval || attempts[0].Source != store.DeployAttemptSourcePoll || attempts[0].CommitSHA != second {
		t.Fatalf("attempts = %+v, want one polled awaiting_approval at %s", attempts, second)
	}
	rel, err := e.db.GetGitSourceReliability(ctx, "web")
	if err != nil || rel.LastSeenHead != second {
		t.Fatalf("last seen head = %+v, %v; want %s", rel, err, second)
	}
	e.head = moved
	e.approveOnly(t)
	if len(e.fetches) != 1 || e.fetches[0].sha != second {
		t.Fatalf("fetches = %+v, want %s", e.fetches, second)
	}
}

func heldRefs(t *testing.T, rt *Router, app string) []string {
	t.Helper()
	repo, _, release, err := rt.sourceCache.OpenMirror(gitPushMirrorURL(app))
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	iter, err := repo.Storer.IterReferences()
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	_ = iter.ForEach(func(r *plumbing.Reference) error {
		if strings.HasPrefix(r.Name().String(), heldRefPrefix) {
			out = append(out, r.Name().String())
		}
		return nil
	})
	return out
}

func TestGitPushToProtectedAppIsHeldThenBuiltFromMirror(t *testing.T) {
	enableAllExperimental()
	db := openTestDB(t)
	b := &pushTestBuilder{fakeBuilder: newFakeBuilder("web:x", nil)}
	cache := sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)
	rt := NewRouter(nil, testBrand(), db, WithBuilder(b), WithSourceCache(cache), WithDeploySafety(db, nil))
	cookie := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	e := newPushEnvFor(t, rt, db, cookie, b)
	token := e.issue(t, "web")

	repo, first := pushWorkRepo(t, map[string]string{"hello.txt": "one"})
	if err := pushTo(repo, e.remoteURL("web"), token, "refs/heads/main:refs/heads/main"); err != nil {
		t.Fatalf("push: %v", err)
	}
	if b.callCount() != 0 {
		t.Fatalf("builder ran %d times before approval", b.callCount())
	}
	attempts := heldAttempts(t, db)
	if len(attempts) != 1 || attempts[0].Status != store.DeployAttemptStatusAwaitingApproval || attempts[0].CommitSHA != first.String() || attempts[0].Source != store.DeployAttemptSourceGitPush {
		t.Fatalf("attempts = %+v, want one awaiting_approval push at %s", attempts, first)
	}
	if refs := heldRefs(t, rt, "web"); len(refs) != 1 {
		t.Fatalf("held refs = %v, want one", refs)
	}

	approver := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy}).ID)
	grantApprovalStepUp(t, rt, approver, "web")
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if rec := serve(rt, authedRequest(t, approver, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", "")); rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	if b.callCount() != 1 || b.pushedHello() != "one" {
		t.Fatalf("after approval calls=%d files=%v, want the pushed content", b.callCount(), b.files)
	}
	if refs := heldRefs(t, rt, "web"); len(refs) != 0 {
		t.Fatalf("held refs after approval = %v, want none", refs)
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && !strings.Contains(advertisedRefs(t, e, token), first.String()) {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(advertisedRefs(t, e, token), first.String()) {
		t.Fatal("approved branch head is not advertised for the next push")
	}
}

func TestApprovedGitPushReplayAdoptsTheHeldAttempt(t *testing.T) {
	enableAllExperimental()
	db := openTestDB(t)
	b := &pushTestBuilder{fakeBuilder: newFakeBuilder("web:x", nil)}
	cache := sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)
	rt := NewRouter(nil, testBrand(), db, WithBuilder(b), WithSourceCache(cache), WithDeploySafety(db, nil))
	cookie := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	e := newPushEnvFor(t, rt, db, cookie, b)
	token := e.issue(t, "web")

	repo, _ := pushWorkRepo(t, map[string]string{"hello.txt": "one"})
	if err := pushTo(repo, e.remoteURL("web"), token, "refs/heads/main:refs/heads/main"); err != nil {
		t.Fatalf("push: %v", err)
	}
	held := heldAttempts(t, db)
	if len(held) != 1 {
		t.Fatalf("held attempts = %+v, want one", held)
	}
	approver := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy}).ID)
	grantApprovalStepUp(t, rt, approver, "web")
	pending, err := db.ListDeployApprovals(context.Background(), store.DeployApprovalStatusPending, "web")
	if err != nil || len(pending) != 1 {
		t.Fatalf("pending = %+v, %v", pending, err)
	}
	if rec := serve(rt, authedRequest(t, approver, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", "")); rec.Code != http.StatusOK {
		t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
	}
	all, err := db.ListDeployAttempts(context.Background(), "web")
	if err != nil || len(all) != 1 || all[0].ID != held[0].ID {
		t.Fatalf("attempts after replay = %+v, %v; want only the adopted %s", all, err, held[0].ID)
	}
}
