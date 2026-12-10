package api

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/repolayout"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/pathfilter"
)

func TestMonorepoPushVerdict(t *testing.T) {
	skip := func([]string) repolayout.Verdict { return repolayout.Verdict{Code: repolayout.CodeUnrelated} }
	hit := func([]string) repolayout.Verdict {
		return repolayout.Verdict{Rebuild: true, Code: repolayout.CodeDependency}
	}
	cases := []struct {
		name    string
		f       pathfilter.Filter
		dep     bool
		files   []string
		graph   func([]string) repolayout.Verdict
		rebuild bool
		code    string
	}{
		{"unknown files", pathfilter.Filter{}, true, nil, skip, true, repolayout.CodeUnknown},
		{"all ignored", pathfilter.Filter{Ignore: []string{"docs/**"}}, true, []string{"docs/a.md"}, hit, false, codePathsIgnored},
		{"graph skip", pathfilter.Filter{}, true, []string{"apps/api/a"}, skip, false, repolayout.CodeUnrelated},
		{"deploy paths add", pathfilter.Filter{Paths: []string{"infra/**"}}, true, []string{"infra/a"}, skip, true, codeDeployPaths},
		{"graph overrides narrow paths", pathfilter.Filter{Paths: []string{"apps/web/**"}}, true, []string{"packages/core/a"}, hit, true, repolayout.CodeDependency},
		{"paths only", pathfilter.Filter{Paths: []string{"apps/web/**"}}, false, []string{"apps/api/a"}, hit, false, codeDeployPaths},
	}
	for _, c := range cases {
		v := pushVerdict(c.f, c.dep, c.files, c.graph)
		if v.Rebuild != c.rebuild || v.Code != c.code {
			t.Errorf("%s: verdict = %+v", c.name, v)
		}
	}
}

func TestMonorepoSpecWatchPaths(t *testing.T) {
	svc := func(paths ...string) spec.Service {
		return spec.Service{Build: spec.Build{Type: spec.BuildDockerfile, WatchPaths: paths}}
	}
	both := map[string]spec.Service{"web": svc("apps/web/**"), "api": svc("apps/api/**")}
	cases := []struct {
		name    string
		gs      store.GitSource
		files   []string
		rebuild bool
	}{
		{"one service matches", store.GitSource{Services: both}, []string{"apps/api/a"}, true},
		{"no service matches", store.GitSource{Services: both}, []string{"README.md"}, false},
		{"unknown files", store.GitSource{Services: both}, nil, true},
		{"one service unfiltered", store.GitSource{Services: map[string]spec.Service{"web": svc("apps/web/**"), "api": svc()}}, []string{"README.md"}, true},
		{"source paths win", store.GitSource{Services: both, DeployPaths: []string{"infra/**"}}, []string{"apps/api/a"}, false},
	}
	for _, c := range cases {
		v := sourcePushVerdict(c.gs, c.files, func([]string) repolayout.Verdict { return repolayout.Verdict{} })
		if v.Rebuild != c.rebuild {
			t.Errorf("%s: verdict = %+v", c.name, v)
		}
	}
	bad := map[string]spec.Service{"web": svc("apps/[")}
	if err := validateGitSourceServices(bad, nil); err == nil {
		t.Error("malformed watch path glob accepted")
	}
}

func TestMonorepoPushDecisionsStored(t *testing.T) {
	_, db := newTestRouterWithGitSourceSecrets(t, newFakeGitSourceSecrets())
	ctx := context.Background()
	for _, sha := range []string{"a", "b", "c"} {
		if err := db.SaveGitPushDecision(ctx, store.GitPushDecision{ServiceName: "web", CommitSHA: sha, Code: "unrelated", Reason: "r"}, 2); err != nil {
			t.Fatal(err)
		}
	}
	got, err := db.ListGitPushDecisions(ctx, "web", 10)
	if err != nil || len(got) != 2 || got[0].CommitSHA != "c" {
		t.Fatalf("decisions = %+v, err %v", got, err)
	}
}
