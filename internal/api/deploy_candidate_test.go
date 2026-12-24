package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/secrets"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

func newCandidateRouter(t *testing.T) (*Router, *store.DB) {
	t.Helper()
	rt, db, _ := newSignedInCandidateRouter(t)
	return rt, db
}

func newSignedInCandidateRouter(t *testing.T) (*Router, *store.DB, *http.Cookie) {
	t.Helper()
	rt, db, cookie := newSafetyRouter(t, stubResolver{digest: newDigest})
	rt.gateSecret = "test-gate" //nolint:gosec // not a credential
	ctx := context.Background()
	s, err := db.GetIngressSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	s.PrimaryDomain, s.AppsBaseDomain = "panel.example.com", "apps.example.com"
	if err := db.UpdateIngressSettings(ctx, s); err != nil {
		t.Fatal(err)
	}
	return rt, db, cookie
}

func candidateCall(t *testing.T, h http.HandlerFunc, method, body string) (*httptest.ResponseRecorder, deployCandidateState) {
	t.Helper()
	rec := canaryCall(t, h, method, body)
	var out deployCandidateState
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func startReadyCandidate(t *testing.T, rt *Router, db *store.DB) store.DeployCandidate {
	t.Helper()
	ctx := context.Background()
	if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusCreated {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	c, err := db.GetDeployCandidate(ctx, "web")
	if err != nil {
		t.Fatal(err)
	}
	ready := []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue, Reason: "Ready"}}
	if err := db.UpsertConditions(ctx, applicationControllerName(c.ServiceName), ready); err != nil {
		t.Fatal(err)
	}
	return c
}

func TestDeployCandidateStaysPrivateAndGoesLiveUnchanged(t *testing.T) {
	rt, db := newCandidateRouter(t)
	ctx := context.Background()
	c := startReadyCandidate(t, rt, db)

	copySvc, err := db.GetDesiredService(ctx, c.ServiceName)
	if err != nil || copySvc.Suspended || copySvc.Image != "nginx:2@"+newDigest {
		t.Fatalf("copy = %+v, %v", copySvc, err)
	}
	if live, _ := db.GetDesiredService(ctx, "web"); live.Image != "nginx:1" {
		t.Fatalf("the live app changed to %s", live.Image)
	}
	gated, err := db.ListLoginGatedApps(ctx)
	if err != nil || !gated[c.ServiceName].Enabled || gated[c.ServiceName].App != "web" {
		t.Fatalf("the copy is not behind the app's sign-in: %+v %v", gated, err)
	}
	if strings.Contains(c.Host, "web") || strings.Contains(c.Host, strings.TrimPrefix(c.ID, "cand_")) {
		t.Fatalf("host %s can be guessed", c.Host)
	}
	apps, err := rt.listPublicApps(ctx)
	if err != nil || len(apps) != 1 {
		t.Fatalf("the copy shows up as an app: %d %v", len(apps), err)
	}
	if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"nginx:3"}`); rec.Code != http.StatusConflict {
		t.Fatalf("second candidate = %d, want 409", rec.Code)
	}

	if rec, _ := candidateCall(t, rt.handlePromoteDeployCandidate, http.MethodPost, ``); rec.Code != http.StatusAccepted {
		t.Fatalf("promote = %d %s", rec.Code, rec.Body)
	}
	if live, _ := db.GetDesiredService(ctx, "web"); live.Image != c.Image && live.Image != copySvc.Image {
		t.Fatalf("live image = %s, want the tried one %s", live.Image, copySvc.Image)
	}
	// Twice: the pass must be safe to repeat.
	for range 2 {
		if err := rt.SweepDeployCandidates(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.GetDesiredService(ctx, c.ServiceName); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("the copy outlived its promotion: %v", err)
	}
	if _, err := db.GetDeployCandidate(ctx, "web"); !errors.Is(err, store.ErrDeployCandidateNotFound) {
		t.Fatalf("the row outlived its promotion: %v", err)
	}
}

func TestDeployCandidatePromoteRefusals(t *testing.T) {
	ctx := context.Background()
	must := func(t *testing.T, err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	edit := func(t *testing.T, db *store.DB, f func(*store.DesiredService)) {
		t.Helper()
		svc, err := db.GetDesiredService(ctx, "web")
		must(t, err)
		f(svc)
		must(t, db.SaveDesiredService(ctx, *svc))
	}
	cases := map[string]struct {
		change func(t *testing.T, db *store.DB, c store.DeployCandidate)
		code   int
	}{
		"config changed": {func(t *testing.T, db *store.DB, _ store.DeployCandidate) {
			edit(t, db, func(s *store.DesiredService) { s.Env = map[string]string{"A": "2"} })
		}, http.StatusConflict},
		"newer version live": {func(t *testing.T, db *store.DB, _ store.DeployCandidate) {
			edit(t, db, func(s *store.DesiredService) { s.Image = "nginx:9" })
		}, http.StatusConflict},
		"copy unhealthy": {func(t *testing.T, db *store.DB, c store.DeployCandidate) {
			must(t, db.UpdateServiceSuspended(ctx, c.ServiceName, true))
		}, http.StatusConflict},
		"app protected": {func(t *testing.T, db *store.DB, _ store.DeployCandidate) {
			must(t, db.SetAppProtection(ctx, "web", "frozen", "u1"))
		}, http.StatusLocked},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			rt, db := newCandidateRouter(t)
			c := startReadyCandidate(t, rt, db)
			tc.change(t, db, c)
			before, _ := db.GetDesiredService(ctx, "web")
			if rec, _ := candidateCall(t, rt.handlePromoteDeployCandidate, http.MethodPost, ``); rec.Code != tc.code {
				t.Fatalf("promote = %d %s, want %d", rec.Code, rec.Body, tc.code)
			}
			if after, _ := db.GetDesiredService(ctx, "web"); after.Image != before.Image {
				t.Fatalf("a refused promote deployed %s", after.Image)
			}
		})
	}
}

func TestDeployCandidateStartRefusals(t *testing.T) {
	ctx := context.Background()
	rt, db := newCandidateRouter(t)
	rt.gateSecret = ""
	if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusConflict {
		t.Fatalf("start without a sign-in = %d, want 409", rec.Code)
	}
	rt.gateSecret = "test-gate" //nolint:gosec // not a credential
	at := time.Now().UTC().Format(time.RFC3339)
	if err := db.SaveProject(ctx, store.Project{ID: "p1", Name: "p1", CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveEnvironment(ctx, store.Environment{ID: "env-prod", ProjectID: "p1", Name: "production", Protected: true, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetServiceEnvironment(ctx, "web", "env-prod"); err != nil {
		t.Fatal(err)
	}
	if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"image":"nginx:2"}`); rec.Code != http.StatusConflict {
		t.Fatalf("start in a protected environment = %d, want 409", rec.Code)
	}
	if list, _ := db.ListDeployCandidates(ctx); len(list) != 0 {
		t.Fatalf("a refused start left %+v", list)
	}
}

func TestDeployCandidateImageChecksEnvContract(t *testing.T) {
	rt, db, cookie := newSignedInCandidateRouter(t)
	start := func() *httptest.ResponseRecorder {
		return serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/candidate", `{"image":"nginx:2"}`))
	}
	requireEnvKey(t, db, "NEED_ME")
	setEnvContractMode(rt, db, "block")
	rec := start()
	if rec.Code != http.StatusConflict {
		t.Fatalf("start without a required key = %d %s, want 409", rec.Code, rec.Body)
	}
	assertBlocked(t, rec.Body, "NEED_ME")
	if list, err := db.ListDeployCandidates(t.Context()); err != nil || len(list) != 0 {
		t.Fatalf("a refused start left %+v, %v", list, err)
	}

	setEnvContractMode(rt, db, "warn")
	rec = start()
	if rec.Code != http.StatusCreated || rec.Header().Get(envContractWarningHeader) != "NEED_ME" {
		t.Fatalf("warn start = %d header %q %s", rec.Code, rec.Header().Get(envContractWarningHeader), rec.Body)
	}
}

func TestDeployCandidateSweepExpiresAndRecovers(t *testing.T) {
	ctx := context.Background()
	rt, db := newCandidateRouter(t)
	c := startReadyCandidate(t, rt, db)
	if err := rt.SweepDeployCandidates(ctx, c.ExpiresAt.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetDesiredService(ctx, c.ServiceName); err != nil {
		t.Fatalf("removed before its time: %v", err)
	}
	if err := rt.SweepDeployCandidates(ctx, c.ExpiresAt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.GetDesiredService(ctx, c.ServiceName); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("expired copy still there: %v", err)
	}
	// A build nothing in this process runs was cut off by a restart.
	now := time.Now().UTC()
	if err := db.CreateDeployCandidate(ctx, store.DeployCandidate{ID: "cand_x", AppName: "web", ServiceName: "web--try-x", Host: "try-x.apps.example.com",
		Status: store.DeployCandidateBuilding, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if err := rt.SweepDeployCandidates(ctx, now); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.GetDeployCandidate(ctx, "web"); got.Status != store.DeployCandidateFailed {
		t.Fatalf("status = %s, want failed", got.Status)
	}
}

// candidateFakeBuilder behaves like the pipeline: hooks run after the build and an error stops the save.
type candidateFakeBuilder struct {
	*fakeBuilder
	// during runs while the build is going on.
	during func()
}

func (b candidateFakeBuilder) Deploy(ctx context.Context, req deploy.Request, _ func(build.ProgressEvent)) (string, error) {
	if b.during != nil {
		b.during()
	}
	d := store.DesiredService{Name: req.ServiceName, Image: req.ImageRepo + ":" + req.CommitSHA, ImageID: "sha256:built"}
	if err := req.RefreshDesired(ctx, &d); err != nil {
		return "", err
	}
	return d.Image, nil
}

func connectCandidateSource(t *testing.T, rt *Router, db *store.DB, during func()) (sha string) {
	t.Helper()
	mk, err := secrets.GenerateMasterKey()
	if err != nil {
		t.Fatal(err)
	}
	rt.gitSourceSecrets = secrets.NewManager(db, mk)
	rt.builder = candidateFakeBuilder{&fakeBuilder{}, during}
	sha = strings.Repeat("a", 40)
	rt.fetch = newFakeFetchWithCommits(t.TempDir(), sha).fetch
	if err := db.SaveGitSource(context.Background(), store.GitSource{ServiceName: "web", RepoURL: "https://git.example.com/web.git", Branch: "main", BuildType: "dockerfile"}); err != nil {
		t.Fatal(err)
	}
	return sha
}

func waitCandidateBuild(t *testing.T, rt *Router, db *store.DB) store.DeployCandidate {
	t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		c, err := db.GetDeployCandidate(context.Background(), "web")
		if err != nil {
			t.Fatal(err)
		}
		if _, busy := rt.candidateBuilds.Load(c.ID); !busy {
			c, _ = db.GetDeployCandidate(context.Background(), "web")
			return c
		}
	}
	t.Fatal("the build did not finish")
	return store.DeployCandidate{}
}

// A gate that closes during a long build stops the trial; a freeze the operator overrode does not.
func TestDeployCandidateBuildRechecksReleaseGates(t *testing.T) {
	ctx := context.Background()
	freeze := func(t *testing.T, db *store.DB) {
		t.Helper()
		if _, err := db.ReplaceDeployFreezeWindows(ctx, store.DeployFreezeScopeApp("web"), []store.DeployFreezeWindow{{Cron: "* * * * *", Duration: time.Hour, Timezone: "UTC", Reason: "test"}}); err != nil {
			t.Error(err)
		}
	}
	t.Run("closed during the build", func(t *testing.T) {
		rt, db := newCandidateRouter(t)
		connectCandidateSource(t, rt, db, func() { freeze(t, db) })
		if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{}`); rec.Code != http.StatusAccepted {
			t.Fatalf("start = %d %s", rec.Code, rec.Body)
		}
		c := waitCandidateBuild(t, rt, db)
		if c.Status != store.DeployCandidateFailed || !strings.Contains(c.Reason, "frozen") {
			t.Fatalf("candidate = %+v, want refused by the freeze", c)
		}
		if _, err := db.GetDesiredService(ctx, c.ServiceName); !errors.Is(err, store.ErrServiceNotFound) {
			t.Fatalf("the refused copy exists: %v", err)
		}
	})
	t.Run("overridden at the start", func(t *testing.T) {
		rt, db := newCandidateRouter(t)
		freeze(t, db)
		connectCandidateSource(t, rt, db, nil)
		if rec, _ := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{"override_freeze":true,"override_reason":"hotfix"}`); rec.Code != http.StatusAccepted {
			t.Fatalf("start = %d %s", rec.Code, rec.Body)
		}
		if c := waitCandidateBuild(t, rt, db); c.Status != store.DeployCandidateRunning {
			t.Fatalf("candidate = %+v, want running", c)
		}
		// The window opened again meanwhile, so only its end time differs.
		gates, err := rt.readReleaseGates(ctx, store.DesiredService{Name: "web"})
		if err != nil || gates.freezeID == "" {
			t.Fatalf("gates = %+v, %v", gates, err)
		}
		gates.freeze = "deploy frozen until earlier"
		if err := rt.recheckReleaseGates(ctx, "web", gates); err != nil {
			t.Fatalf("an overridden freeze closed again: %v", err)
		}
	})
}

func TestDeployCandidateRunsInitContainersOnlyWhenAsked(t *testing.T) {
	ctx := context.Background()
	for body, want := range map[string]int{`{"image":"nginx:2"}`: 0, `{"image":"nginx:2","with_init_and_sidecars":true}`: 1} {
		rt, db := newCandidateRouter(t)
		svc, err := db.GetDesiredService(ctx, "web")
		if err != nil {
			t.Fatal(err)
		}
		svc.InitContainers = []spec.InitContainer{{Name: "migrate", Command: []string{"migrate"}}}
		if err := db.SaveDesiredService(ctx, *svc); err != nil {
			t.Fatal(err)
		}
		rec, st := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, body)
		if rec.Code != http.StatusCreated || !st.HasInitOrSidecars || !strings.Contains(strings.Join(st.Notes, " "), "init containers") {
			t.Fatalf("%s: start = %d %s", body, rec.Code, rec.Body)
		}
		got, err := db.GetDesiredService(ctx, st.Candidate.Service)
		if err != nil || len(got.InitContainers) != want {
			t.Fatalf("%s: copy init containers = %+v, %v; want %d", body, got, err, want)
		}
	}
}

func TestAgentCapCountsTrialCanaryAndSplitDeploys(t *testing.T) {
	for _, route := range []string{"candidate", "candidate/promote", "canary", "canary/promote", "split", "split/promote"} {
		if got := agentActionKind(agentRequest{Method: http.MethodPost, Pattern: "POST /api/v1/apps/{name}/" + route}); got != store.AgentActionDeploy {
			t.Errorf("%s counts as %q, want a deploy", route, got)
		}
	}
}

func TestDeployCandidateBuildsFromTheConnectedSource(t *testing.T) {
	ctx := context.Background()
	rt, db := newCandidateRouter(t)
	sha := connectCandidateSource(t, rt, db, nil)
	if rec, st := candidateCall(t, rt.handleStartDeployCandidate, http.MethodPost, `{}`); rec.Code != http.StatusAccepted || st.Candidate == nil || st.Candidate.Status != candidateStateBuilding && st.Candidate.Status != candidateStateStarting {
		t.Fatalf("start = %d %s", rec.Code, rec.Body)
	}
	c := waitCandidateBuild(t, rt, db)
	if c.Status != store.DeployCandidateRunning || c.Image != "web:"+sha || c.CommitSHA != sha {
		t.Fatalf("candidate = %+v", c)
	}
	if live, _ := db.GetDesiredService(ctx, "web"); live.Image != "nginx:1" {
		t.Fatalf("the live app changed to %s", live.Image)
	}
	if attempts, _ := db.ListDeployAttempts(ctx, "web"); len(attempts) != 0 {
		t.Fatalf("the app's deploy history lists a version that never went live: %+v", attempts)
	}
	if status, msg := rt.checkFinalImageRepo(ctx, "web", "web", true); status != 0 {
		t.Fatalf("the copy blocks the app's own builds: %s", msg)
	}
	if rec, st := candidateCall(t, rt.handleDiscardDeployCandidate, http.MethodDelete, ``); rec.Code != http.StatusOK || st.Candidate != nil {
		t.Fatalf("discard = %d %s", rec.Code, rec.Body)
	}
	if _, err := db.GetDesiredService(ctx, c.ServiceName); !errors.Is(err, store.ErrServiceNotFound) {
		t.Fatalf("discarded copy still there: %v", err)
	}
}
