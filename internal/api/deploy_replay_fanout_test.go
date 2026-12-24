package api

import (
	"context"
	"errors"
	"net/http"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/storage/memory"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/sourcecache"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// crashBuilder writes desired state like the pipeline does, and recovers attempts as a new boot would once dieAfter
// services were written. Nothing is written after that.
type crashBuilder struct {
	db       *store.DB
	dieAfter int
	// before runs ahead of each write, for work that lands in the middle of this run.
	before func(name string)

	calls, saved int
	dead         bool
}

var errCrashed = errors.New("process gone")

func (b *crashBuilder) write(ctx context.Context, name, app string, order *store.DeployOrder) error {
	if b.dead {
		return errCrashed
	}
	b.calls++
	if b.before != nil {
		b.before(name)
	}
	if b.dieAfter > 0 {
		svc := store.DesiredService{Name: name, Image: name + ":bbb", Port: 80}
		var err error
		if order != nil {
			err = b.db.SaveDesiredServiceOrdered(ctx, svc, *order, deploy.CheckOrder)
		} else {
			err = b.db.SaveDesiredService(ctx, svc)
		}
		if err != nil {
			return err
		}
		if app != "" {
			if err := b.db.UpdateServiceApp(ctx, name, app); err != nil {
				return err
			}
		}
		b.saved++
	}
	if b.saved == b.dieAfter {
		b.dead = true
		if _, err := b.db.RecoverInterruptedDeployAttempts(ctx, time.Now()); err != nil {
			return err
		}
		return errCrashed
	}
	return nil
}

func (b *crashBuilder) Deploy(ctx context.Context, req deploy.Request, _ func(build.ProgressEvent)) (string, error) {
	return req.ServiceName + ":bbb", b.write(ctx, req.ServiceName, "", req.Order)
}

func (b *crashBuilder) DeploySpec(ctx context.Context, req deploy.MultiRequest, _ func(string, build.ProgressEvent)) ([]deploy.ServiceOutcome, error) {
	var names []string
	for key := range req.Services {
		names = append(names, req.AppName+"-"+key)
	}
	sort.Strings(names)
	if err := req.CheckServices(ctx, names); err != nil {
		return nil, err
	}
	var out []deploy.ServiceOutcome
	for _, n := range names {
		out = append(out, deploy.ServiceOutcome{ServiceName: n, Err: b.write(ctx, n, req.AppName, nil)})
	}
	return out, nil
}

// A git deploy is settled after a restart only when that run had returned with every service deployed.
func TestInterruptedGitReplayRunsAgainUntilItReturned(t *testing.T) {
	ctx := context.Background()
	siblings := map[string]store.GitSourceBuild{"worker": {}, "cron": {}}
	services := map[string]spec.Service{"api": {Build: spec.Build{Type: spec.BuildDockerfile}}, "web": {Build: spec.Build{Type: spec.BuildDockerfile}}}
	for _, tc := range []struct {
		name     string
		siblings map[string]store.GitSourceBuild
		services map[string]spec.Service
		dieAfter int
		want     string
	}{
		{"one service, written but not returned", nil, nil, 1, store.DeployAttemptStatusHeld},
		{"one service, returned", nil, nil, 100, store.DeployAttemptStatusSucceeded},
		{"additional services, one left", siblings, nil, 2, store.DeployAttemptStatusHeld},
		{"additional services, returned", siblings, nil, 100, store.DeployAttemptStatusSucceeded},
		{"services spec, last one written but not returned", nil, services, 2, store.DeployAttemptStatusHeld},
		{"services spec, returned", nil, services, 100, store.DeployAttemptStatusSucceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, db, _, gs := newWebhookQueueRouter(t)
			gs.Services, gs.AdditionalServices = tc.services, tc.siblings
			if err := db.SaveApp(ctx, store.App{ID: "web", Name: "web"}); err != nil {
				t.Fatal(err)
			}
			seedHeldGitDeploy(t, db, gs)
			r := deploy.Releaser{Store: db, Freeze: noFreezeWindows{}, Handlers: rt.ReleaseHandlers()}
			b := &crashBuilder{db: db, dieAfter: tc.dieAfter}
			rt.builder = b
			if _, err := r.ReleaseDue(ctx); err != nil {
				t.Fatal(err)
			}
			if b.dead != (tc.dieAfter < 100) {
				t.Fatalf("crashed = %v after %d services", b.dead, b.saved)
			}
			if !b.dead {
				// The process went away after the deploy returned and before its row was settled.
				if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET status = ? WHERE id = 'dep_git'`, store.DeployAttemptStatusRunning); err != nil {
					t.Fatal(err)
				}
				if _, err := db.RecoverInterruptedDeployAttempts(ctx, time.Now()); err != nil {
					t.Fatal(err)
				}
			}
			if got := attemptStatus(t, db, "dep_git"); got.Status != tc.want {
				t.Fatalf("recovered attempt = %q %q, want %q", got.Status, got.Reason, tc.want)
			}
			next := &crashBuilder{db: db, dieAfter: 100}
			rt.builder = next
			if _, err := r.ReleaseDue(ctx); err != nil {
				t.Fatal(err)
			}
			if replayed := next.calls > 0; replayed != (tc.want == store.DeployAttemptStatusHeld) {
				t.Fatalf("replay deployed %d services after status %q", next.calls, tc.want)
			}
		})
	}
}

// seedHeldGitDeploy saves gs with its additional services and a held webhook deploy of it.
func seedHeldGitDeploy(t *testing.T, db *store.DB, gs store.GitSource) {
	t.Helper()
	ctx := context.Background()
	for name := range gs.AdditionalServices {
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: name + ":aaa", Port: 80}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.SaveGitSource(ctx, gs); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveDeployAttempt(ctx, store.DeployAttempt{
		ID: "dep_git", ServiceName: "web", Image: "web:bbb", CommitSHA: "bbb", Source: store.DeployAttemptSourceWebhook,
		Status: store.DeployAttemptStatusHeld, StartedAt: time.Now(),
		HeldRequest: `{"kind":"git","checkout_ref":"bbb","commit_label":"bbb","commit_sha":"bbb","branch":"main","requested_by_type":"system","requested_by":"system","origin":"webhook"}`,
	}); err != nil {
		t.Fatal(err)
	}
}

// A queued deploy's row must outlive its additional services, or a restart in between never deploys them.
func TestQueuedGitDeployStaysRunningUntilSiblingsDeploy(t *testing.T) {
	ctx := context.Background()
	rt, db, _, gs := newWebhookQueueRouter(t)
	gs.AdditionalServices = map[string]store.GitSourceBuild{"worker": {}}
	seedHeldGitDeploy(t, db, gs)
	if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET status = ? WHERE id = 'dep_git'`, store.DeployAttemptStatusRunning); err != nil {
		t.Fatal(err)
	}
	b := &crashBuilder{db: db, dieAfter: 100}
	b.before = func(name string) {
		if got := attemptStatus(t, db, "dep_git"); got.Status != store.DeployAttemptStatusRunning {
			t.Fatalf("queued row while deploying %s = %q, want running", name, got.Status)
		}
		if want := 2 * rt.appBuildTimeout(ctx, "web"); name == "worker" && (want <= 0 || rt.reaper.bound("dep_git") != want) {
			t.Fatalf("reaper bound while deploying %s = %s, want %s", name, rt.reaper.bound("dep_git"), want)
		}
	}
	rt.builder = b
	a := attemptStatus(t, db, "dep_git")
	if err := rt.replayQueued(withAdoptedAttempt(ctx, a.ID), a); err != nil {
		t.Fatal(err)
	}
	if b.saved != 2 {
		t.Fatalf("deployed %d services, want web and worker", b.saved)
	}
	if got := attemptStatus(t, db, "dep_git"); got.Status != store.DeployAttemptStatusSucceeded {
		t.Fatalf("queued row = %q, want succeeded", got.Status)
	}
	rows, err := db.ListDeployAttempts(ctx, "worker")
	if err != nil || len(rows) != 1 {
		t.Fatalf("worker attempts = %+v, %v; want its own row", rows, err)
	}
}

// A sibling building a newer commit from its own git source still wins over an older replay that fans out to it late.
func TestGitReplayFanOutDoesNotSupersedeSiblingsOwnDeploy(t *testing.T) {
	ctx := context.Background()
	rt, db, _, gs := newWebhookQueueRouter(t)
	gs.AdditionalServices = map[string]store.GitSourceBuild{"worker": {}}
	seedHeldGitDeploy(t, db, gs)
	var own store.DeployOrder
	b := &crashBuilder{db: db, dieAfter: 100}
	b.before = func(name string) {
		if name != "web" {
			return
		}
		// The sibling's own push is triggered while the replay still deploys web, and is slower to build.
		own = *rt.nextOrder(ctx, "worker", "ccc", "bbb", time.Now())
	}
	rt.builder = b
	r := deploy.Releaser{Store: db, Freeze: noFreezeWindows{}, Handlers: rt.ReleaseHandlers()}
	if _, err := r.ReleaseDue(ctx); err != nil {
		t.Fatal(err)
	}
	if b.saved != 2 {
		t.Fatalf("replay wrote %d services, want web and worker", b.saved)
	}
	if err := db.SaveDesiredServiceOrdered(ctx, store.DesiredService{Name: "worker", Image: "worker:ccc", Port: 80}, own, deploy.CheckOrder); err != nil {
		t.Fatalf("sibling's own newer deploy refused: %v", err)
	}
}

// A push replayed after its deploy moves its branch forward, or replaces the head it was pushed over.
func TestAdvancePushedBranchNeverRewinds(t *testing.T) {
	repo, err := git.Init(memory.NewStorage(), nil)
	if err != nil {
		t.Fatal(err)
	}
	commit := func(msg string, parents ...plumbing.Hash) *object.Commit {
		obj := repo.Storer.NewEncodedObject()
		if err := (&object.Commit{Message: msg, ParentHashes: parents}).Encode(obj); err != nil {
			t.Fatal(err)
		}
		h, err := repo.Storer.SetEncodedObject(obj)
		if err != nil {
			t.Fatal(err)
		}
		c, err := repo.CommitObject(h)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	one := commit("one")
	two := commit("two", one.Hash)
	other := commit("other", one.Hash)
	for _, step := range []struct {
		name   string
		pushed *object.Commit
		before plumbing.Hash
		want   *object.Commit
		moved  bool
	}{
		{"missing", one, plumbing.ZeroHash, one, true},
		{"forward", two, plumbing.ZeroHash, two, true},
		{"older", one, plumbing.ZeroHash, two, false},
		{"diverged", other, one.Hash, two, false},
		{"force push over the current head", other, two.Hash, other, true},
	} {
		moved, err := advancePushedBranch(repo, "main", step.pushed, step.before)
		if err != nil || moved != step.moved {
			t.Fatalf("%s: moved = %v, %v; want %v", step.name, moved, err, step.moved)
		}
		ref, err := repo.Reference(plumbing.NewBranchReferenceName("main"), true)
		if err != nil || ref.Hash() != step.want.Hash {
			t.Fatalf("%s: branch = %v, %v; want %s", step.name, ref, err, step.want.Message)
		}
	}
}

// An approved force push moves the branch to the commit it deployed.
func TestApprovedForcePushMovesBranch(t *testing.T) {
	enableAllExperimental()
	ctx := context.Background()
	db := openTestDB(t)
	pb := &pushTestBuilder{fakeBuilder: newFakeBuilder("web:x", nil)}
	cache := sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)
	rt := NewRouter(nil, testBrand(), db, WithBuilder(pb), WithSourceCache(cache), WithDeploySafety(db, nil))
	cookie := loginTestSession(t, rt, db)
	seedProtectedDeployFixture(t, db)
	e := newPushEnvFor(t, rt, db, cookie, pb)
	token := e.issue(t, "web")
	rt.builder = &crashBuilder{db: db, dieAfter: 100}
	approver := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy}).ID)
	grantApprovalStepUp(t, rt, approver, "web")
	before := plumbing.ZeroHash
	for _, content := range []string{"one", "rewritten"} {
		// Each work repo has its own root commit, so the second push shares no history with the first.
		repo, head := pushWorkRepo(t, map[string]string{"hello.txt": content})
		if err := pushTo(repo, e.remoteURL("web"), token, "+refs/heads/main:refs/heads/main"); err != nil {
			t.Fatalf("push %s: %v", content, err)
		}
		pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web")
		if err != nil || len(pending) != 1 {
			t.Fatalf("pending = %+v, %v", pending, err)
		}
		if req, ok := rt.heldRequestOf(ctx, pending[0].HeldAttemptID); !ok || req.Before != before.String() {
			t.Fatalf("held before = %q, want %s", req.Before, before)
		}
		if rec := serve(rt, authedRequest(t, approver, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", "")); rec.Code != http.StatusOK {
			t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
		}
		if refs := advertisedRefs(t, e, token); !strings.Contains(refs, head.String()+" refs/heads/main") {
			t.Fatalf("push %s: branch is not at %s: %s", content, head, refs)
		}
		before = head
	}
}

// An approved push cut off after its deploy returned is not built twice, but its branch still advances.
func TestInterruptedApprovedPushBuildsAgainUntilItReturned(t *testing.T) {
	enableAllExperimental()
	ctx := context.Background()
	for name, done := range map[string]bool{"written but not returned": false, "returned": true} {
		t.Run(name, func(t *testing.T) {
			db := openTestDB(t)
			pb := &pushTestBuilder{fakeBuilder: newFakeBuilder("web:x", nil)}
			cache := sourcecache.New(sourcecache.Config{Dir: t.TempDir()}, nil)
			rt := NewRouter(nil, testBrand(), db, WithBuilder(pb), WithSourceCache(cache), WithDeploySafety(db, nil))
			cookie := loginTestSession(t, rt, db)
			seedProtectedDeployFixture(t, db)
			e := newPushEnvFor(t, rt, db, cookie, pb)
			token := e.issue(t, "web")
			repo, head := pushWorkRepo(t, map[string]string{"hello.txt": "one"})
			if err := pushTo(repo, e.remoteURL("web"), token, "refs/heads/main:refs/heads/main"); err != nil {
				t.Fatalf("push: %v", err)
			}
			first := &crashBuilder{db: db, dieAfter: 1}
			if done {
				first.dieAfter = 100
			}
			rt.builder = first
			approver := sessionCookieForTest(t, rt, storeUserWithAbilitiesForTest(t, db, "approver@example.com", []string{AbilityRead, AbilityDeploy}).ID)
			grantApprovalStepUp(t, rt, approver, "web")
			pending, err := db.ListDeployApprovals(ctx, store.DeployApprovalStatusPending, "web")
			if err != nil || len(pending) != 1 {
				t.Fatalf("pending = %+v, %v", pending, err)
			}
			if rec := serve(rt, authedRequest(t, approver, http.MethodPost, "/api/v1/deploy-approvals/"+pending[0].ID+"/approve", "")); rec.Code != http.StatusOK {
				t.Fatalf("approve = %d %s", rec.Code, rec.Body.String())
			}
			if first.dead == done {
				t.Fatalf("first run crashed = %v", first.dead)
			}
			// The test process lives on and settles the row; a real crash leaves it as boot recovery put it.
			if _, err := db.ExecContext(ctx, `UPDATE deploy_attempts SET status = ? WHERE id = ?`, store.DeployAttemptStatusHeld, pending[0].HeldAttemptID); err != nil {
				t.Fatal(err)
			}
			next := &crashBuilder{db: db, dieAfter: 100}
			rt.builder = next
			r := deploy.Releaser{Store: db, Freeze: noFreezeWindows{}, Handlers: rt.ReleaseHandlers()}
			if _, err := r.ReleaseDue(ctx); err != nil {
				t.Fatal(err)
			}
			if rebuilt := next.calls > 0; rebuilt == done {
				t.Fatalf("second run built %d times, first returned = %v", next.calls, done)
			}
			if got := attemptStatus(t, db, pending[0].HeldAttemptID); got.Status != store.DeployAttemptStatusSucceeded {
				t.Fatalf("attempt = %q %q, want succeeded", got.Status, got.Reason)
			}
			if !strings.Contains(advertisedRefs(t, e, token), head.String()) {
				t.Fatal("the pushed branch did not advance")
			}
		})
	}
}
