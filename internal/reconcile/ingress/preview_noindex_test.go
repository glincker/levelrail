package ingress

import (
	"context"
	"log/slog"
	"slices"
	"testing"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

type noindexStore struct{ *fakeStore }

func (noindexStore) ListPreviewEnvironments(context.Context) ([]store.PreviewEnvironment, error) {
	return []store.PreviewEnvironment{{AppName: "web", PreviewAppID: "web-pr-3"}}, nil
}

func (noindexStore) ListBranchDeploys(context.Context) ([]store.BranchDeploy, error) {
	return []store.BranchDeploy{{AppName: "web", DeployAppID: "web-staging"}}, nil
}

func (noindexStore) DomainOwnerOf(context.Context, string) (string, bool, error) {
	return "", false, nil
}

func (noindexStore) GetPreviewAppSettings(context.Context, string) (store.PreviewAppSettings, error) {
	return store.PreviewAppSettings{}, nil
}

func (noindexStore) GetDomainBasicAuth(context.Context, string) (store.DomainBasicAuth, bool, error) {
	return store.DomainBasicAuth{}, false, nil
}

func (noindexStore) SetDomainBasicAuth(context.Context, string, string) error { return nil }

func TestPreviewNoindex_HidesPreviewHostsOnly(t *testing.T) {
	for _, on := range []bool{true, false} {
		services := []store.DesiredService{
			{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}},
			{Name: "web-pr-3", Image: "img:v1", Port: 80, Domains: []string{"pr-3.example.com"}},
			{Name: "web-staging", Image: "img:v1", Port: 80, Domains: []string{"staging.example.com"}},
		}
		rt := newFakeRuntime()
		for i, s := range services {
			rt.seedRunning(application.ContainerName(s.Name, s.Image, ""), 34567+i)
		}
		applier := &fakeApplier{}
		c := New(noindexStore{&fakeStore{services: services}}, rt, applier, WithLogger(slog.New(slog.DiscardHandler)),
			WithPreviewNoindex(func(context.Context) bool { return on }))
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatalf("Reconcile() error = %v", err)
		}
		routed, hidden := map[string]bool{}, map[string]bool{}
		for _, r := range applier.routes(t) {
			if len(r.Match) == 0 {
				continue
			}
			for _, h := range r.Match[0].Host {
				routed[h] = true
				hidden[h] = hidden[h] || slices.Contains(r.Match[0].Path, "/robots.txt")
			}
		}
		for host, want := range map[string]bool{"web.example.com": false, "pr-3.example.com": on, "staging.example.com": on} {
			if !routed[host] || hidden[host] != want {
				t.Errorf("on=%v %s: routed=%v hidden=%v, want hidden=%v", on, host, routed[host], hidden[host], want)
			}
		}
	}
}

func TestPreviewNoindex_HidesStaticPreviewRoutes(t *testing.T) {
	set := noindexSet{"site-pr-3": "site"}
	for name, want := range map[string]bool{"site": false, "site-pr-3": true} {
		routes := []ingress.StaticRoute{{Hosts: []string{name + ".example.com"}, RootDir: "/srv/" + name}}
		set.hideStatic(name, routes)
		if routes[0].Hidden != want {
			t.Errorf("%s: hidden=%v, want %v", name, routes[0].Hidden, want)
		}
	}
}
