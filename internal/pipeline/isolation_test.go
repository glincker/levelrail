package pipeline

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

const isoPipeline = `
version: 1
name: ci
on:
  manual: {}
  pull_request: {forks: allow}
jobs:
  test:
    image: alpine
    cache: [{key: deps, path: /cache}]
    steps:
      - run: echo ${{ secrets.TOKEN }}
`

func TestForkRunGetsNoSecrets(t *testing.T) {
	hs := newHarness(t, okHandler)
	hs.forkOnControlPlane = true
	p := hs.save(isoPipeline)
	r := hs.start(p, StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc", Fork: true})
	got := hs.done(r.ID)
	if got.Status != store.PipelineStatusFailed || !strings.Contains(hs.dump(r.ID)+hs.logs(r.ID), "not available") {
		t.Fatalf("status=%s %s", got.Status, hs.dump(r.ID))
	}
	// A manual rerun of the same commit keeps the restriction.
	again, err := hs.e.Rerun(context.Background(), r.ID, "me", p)
	if err != nil {
		t.Fatal(err)
	}
	if again.Isolation != store.PipelineIsolationFork {
		t.Fatalf("rerun isolation = %q", again.Isolation)
	}
}

func TestSameRepoPullRequestSecretsAndOptOut(t *testing.T) {
	hs := newHarness(t, okHandler)
	r := hs.start(hs.save(isoPipeline), StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc"})
	if got := hs.done(r.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("default: status=%s %s", got.Status, hs.dump(r.ID))
	}
	out := strings.Replace(isoPipeline, "forks: allow", "forks: allow, secrets: none", 1)
	r = hs.start(hs.save(out), StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc"})
	if got := hs.done(r.ID); got.Status != store.PipelineStatusFailed {
		t.Fatalf("opt out: status=%s %s", got.Status, hs.dump(r.ID))
	}
}

func TestForkRunIsolation(t *testing.T) {
	hs := newHarness(t, okHandler)
	plain := strings.Replace(isoPipeline, "echo ${{ secrets.TOKEN }}", "echo hi", 1)
	p := hs.save(plain)

	r := hs.start(p, StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc", Fork: true})
	hs.done(r.ID)
	if !strings.Contains(hs.dump(r.ID), "control plane") {
		t.Fatalf("fork run must be refused on the control plane: %s", hs.dump(r.ID))
	}

	hs.forkOnControlPlane = true
	r = hs.start(p, StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc", Fork: true})
	if got := hs.done(r.ID); got.Status != store.PipelineStatusSucceeded {
		t.Fatalf("allowed: status=%s %s", got.Status, hs.dump(r.ID))
	}
	fork := hs.rt.jobSpec(t, r.ID)
	if len(fork.Volumes) != 2 || fork.PidsLimit <= 0 || !slices.Contains(fork.CapDrop, "ALL") || !slices.Contains(fork.SecurityOpt, "no-new-privileges") {
		t.Fatalf("fork spec = %+v", fork)
	}

	trusted := hs.start(p, StartOptions{})
	hs.done(trusted.ID)
	pr := hs.start(p, StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc"})
	hs.done(pr.ID)
	a, b := hs.rt.jobSpec(t, trusted.ID), hs.rt.jobSpec(t, pr.ID)
	if len(a.Volumes) != 3 || len(b.Volumes) != 3 || a.Volumes[2].Name == b.Volumes[2].Name {
		t.Fatalf("cache volumes shared: trusted=%v pr=%v", a.Volumes, b.Volumes)
	}
	if len(a.CapDrop) != 0 || a.PidsLimit != 0 {
		t.Fatalf("trusted spec changed: %+v", a)
	}
}

func TestForkRunNoOIDCOrControlSteps(t *testing.T) {
	hs := newHarness(t, okHandler)
	hs.forkOnControlPlane = true
	y := `
version: 1
name: ci
on: {pull_request: {forks: allow}}
jobs:
  ship:
    image: alpine
    steps:
      - uses: build
`
	r := hs.start(hs.save(y), StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc", Fork: true})
	if got := hs.done(r.ID); got.Status != store.PipelineStatusFailed || !strings.Contains(hs.dump(r.ID)+hs.logs(r.ID), "not available") {
		t.Fatalf("status=%s %s", got.Status, hs.dump(r.ID))
	}
	jr := &jobRun{e: hs.e, run: store.PipelineRun{Isolation: store.PipelineIsolationFork}, def: &Definition{}, jd: &Job{OIDC: &OIDCRequest{Audience: "x"}}, mask: &masker{}}
	env, err := jr.stepEnv(context.Background(), Step{}, Scope{Vars: map[string]string{}})
	if err != nil || env["PIPELINE_OIDC_TOKEN"] != "" || env["PIPELINE_OIDC_REQUEST_TOKEN"] != "" {
		t.Fatalf("oidc must be off: %v %v", env, err)
	}
}

func TestRerunKeepsPullRequestTrust(t *testing.T) {
	hs := newHarness(t, okHandler)
	p := hs.save(isoPipeline)
	for _, tc := range []struct {
		name      string
		number    int
		isolation string
	}{{"numbered", 7, ""}, {"unnumbered fails closed", 0, store.PipelineIsolationRestricted}} {
		r := hs.start(p, StartOptions{Trigger: TriggerPullRequest, Ref: "refs/heads/x", SHA: "abc", PRNumber: tc.number})
		hs.done(r.ID)
		again, err := hs.e.Rerun(context.Background(), r.ID, "me", p)
		if err != nil {
			t.Fatal(err)
		}
		hs.done(again.ID)
		if again.PRNumber != tc.number || again.Isolation != tc.isolation || !untrustedRun(again) || stepCacheWritable(again) {
			t.Fatalf("%s: rerun is trusted: %+v", tc.name, again)
		}
	}
	numbered := store.PipelineRun{TriggerKind: TriggerManual, PRNumber: 7}
	if !untrustedRun(numbered) || stepCacheWritable(numbered) {
		t.Fatal("a run with a pull request number is a pull request run")
	}
}

func TestForkRunRefusesLocalNodeByID(t *testing.T) {
	hs := newHarness(t, okHandler)
	hs.e.cfg.IsLocalNode = func(id string) bool { return id == "cp-node" }
	fork := store.PipelineRun{Isolation: store.PipelineIsolationFork}
	if err := hs.e.refuseForkNode(context.Background(), fork, "cp-node"); err == nil {
		t.Fatal("the control plane's own node id must be refused")
	}
	if err := hs.e.refuseForkNode(context.Background(), fork, "builder"); err != nil {
		t.Fatalf("other node refused: %v", err)
	}
	if err := hs.e.refuseForkNode(context.Background(), store.PipelineRun{}, "cp-node"); err != nil {
		t.Fatalf("trusted run refused: %v", err)
	}
}

func TestScopedOwnerStepResolvesNoSecrets(t *testing.T) {
	for _, owner := range []string{store.InstancePipelineOwner(), store.ProjectPipelineOwner("p1")} {
		jr := &jobRun{e: &Engine{}, run: store.PipelineRun{AppName: owner}, def: &Definition{}, jd: &Job{}}
		// A project owner never falls back to the app namespace; without project env it resolves nothing.
		jr.e.cfg.Secrets, jr.mask = fakeSecrets{"TOKEN": "app-value"}, &masker{}
		sc, err := jr.stepScope(context.Background(), Step{Secrets: []string{"TOKEN"}})
		if err == nil || sc.Vars["secrets.TOKEN"] != "" {
			t.Errorf("%s: resolved a secret, err = %v", owner, err)
		}
		if owner == store.InstancePipelineOwner() && !errors.Is(err, errScopedSecrets) {
			t.Errorf("%s: err = %v, want errScopedSecrets", owner, err)
		}
		e := &Engine{cfg: Config{OIDCIssuer: func(context.Context, OIDCTokenRequest) (string, error) { return "minted", nil }}}
		jr = &jobRun{e: e, mask: &masker{}, run: store.PipelineRun{AppName: owner}, def: &Definition{}, jd: &Job{OIDC: &OIDCRequest{Audience: "aud"}}}
		env, err := jr.stepEnv(context.Background(), Step{}, Scope{})
		if err != nil || env["PIPELINE_OIDC_TOKEN"] != "" {
			t.Errorf("%s: scoped owner got an oidc token, err = %v", owner, err)
		}
	}
}
