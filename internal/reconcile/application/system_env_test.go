package application

import (
	"context"
	"errors"
	"maps"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type fakeSystemEnv struct {
	info store.ReleaseInfo
	err  error
}

func (f *fakeSystemEnv) GetReleaseInfo(context.Context, string, string) (store.ReleaseInfo, error) {
	return f.info, f.err
}

func (f *fakeSystemEnv) GetEnvironment(context.Context, string) (store.Environment, error) {
	return store.Environment{Name: "production"}, f.err
}

func TestSystemEnvOfNewContainer(t *testing.T) {
	const sha = "0123456789abcdef0123456789abcdef01234567"
	known := store.ReleaseInfo{DeployID: "dep1", Commit: sha, Branch: "main"}
	all := map[string]string{
		SystemEnvGitCommit: sha, SystemEnvGitBranch: "main", SystemEnvDeployID: "dep1",
		SystemEnvAppURL: "https://a.example.com", SystemEnvEnvironment: "production",
	}
	for _, tc := range []struct {
		name string
		src  fakeSystemEnv
		off  bool
		env  map[string]string
		want map[string]string
	}{
		{"git deploy", fakeSystemEnv{info: known}, false, nil, all},
		{"the app's own value wins, an empty one too", fakeSystemEnv{info: known}, false,
			map[string]string{SystemEnvAppURL: "https://mine.example.com", SystemEnvGitBranch: ""},
			map[string]string{
				SystemEnvGitCommit: sha, SystemEnvGitBranch: "", SystemEnvDeployID: "dep1",
				SystemEnvAppURL: "https://mine.example.com", SystemEnvEnvironment: "production",
			}},
		{"image deploy has no commit", fakeSystemEnv{info: store.ReleaseInfo{DeployID: "dep2"}}, false, nil,
			map[string]string{SystemEnvDeployID: "dep2", SystemEnvAppURL: "https://a.example.com", SystemEnvEnvironment: "production"}},
		{"a ref name is not a commit", fakeSystemEnv{info: store.ReleaseInfo{DeployID: "dep3", Commit: "main"}}, false, nil,
			map[string]string{SystemEnvDeployID: "dep3", SystemEnvAppURL: "https://a.example.com", SystemEnvEnvironment: "production"}},
		{"unreadable history never blocks the deploy", fakeSystemEnv{err: errors.New("locked")}, false, nil,
			map[string]string{SystemEnvAppURL: "https://a.example.com"}},
		{"turned off", fakeSystemEnv{info: known}, true, map[string]string{"A": "1"}, map[string]string{"A": "1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt := newFakeRuntime(8080)
			desired := &store.DesiredService{Name: "web", Image: "app:v1", Env: tc.env, EnvironmentID: "env1"}
			before := maps.Clone(tc.env)
			c := New("web", &fakeStore{svc: desired}, rt, WithSystemEnv(SystemEnvSource{
				Store:   &tc.src,
				Enabled: func(context.Context) bool { return !tc.off },
				AppURL:  func(context.Context, string) string { return "https://a.example.com" },
			}))
			if _, err := c.Reconcile(t.Context()); err != nil {
				t.Fatal(err)
			}
			if !maps.Equal(rt.lastCreateEnv, tc.want) {
				t.Errorf("env = %v, want %v", rt.lastCreateEnv, tc.want)
			}
			if !maps.Equal(desired.Env, before) {
				t.Errorf("desired env was changed to %v", desired.Env)
			}
		})
	}
}

// Turning the variables on (an upgrade) or changing what they say must not replace a running
// container, nor stop a napped one from resuming.
func TestSystemEnvNeverRecreatesRunningContainer(t *testing.T) {
	desired := &store.DesiredService{Name: "web", Image: "app:v1", Env: map[string]string{"A": "1"}}
	rt := newFakeRuntime(8080)
	st := &fakeStore{svc: desired}
	src := &fakeSystemEnv{}
	url := "https://old.example.com"
	with := WithSystemEnv(SystemEnvSource{Store: src, AppURL: func(context.Context, string) string { return url }})

	pass := func(step string, opts ...Option) {
		t.Helper()
		c := New("web", st, rt, opts...)
		if _, err := c.Reconcile(t.Context()); err != nil {
			t.Fatalf("%s: %v", step, err)
		}
		if rt.createCalls != 1 {
			t.Fatalf("%s: container created %d times, want 1", step, rt.createCalls)
		}
	}
	pass("before the upgrade")
	pass("after the upgrade", with)
	url, src.info = "https://new.example.com", store.ReleaseInfo{DeployID: "dep9"}
	pass("after a domain change", with)

	plain, err := New("web", st, rt).napResolved(t.Context(), desired)
	if err != nil {
		t.Fatal(err)
	}
	created := New("web", st, newFakeRuntime(8080), with)
	name := ContainerName("web", NameImage(*desired), "")
	if err := created.createAndStart(t.Context(), name, desired, nil); err != nil {
		t.Fatal(err)
	}
	if got := created.takeResolved(name); got != plain {
		t.Error("system variables changed the release fingerprint")
	}
}
