package ingress

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/meshpath"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type fakePaths struct{ path meshpath.Path }

func (f *fakePaths) Path(context.Context, string) (meshpath.Path, error) { return f.path, nil }

func remoteSvc() store.DesiredService {
	return store.DesiredService{Name: "nodes-web", Image: "nginx:1", Port: 80, NodeID: "node-2", Domains: []string{"nodes-web.example.com"}}
}

func crossNodeCond(res reconcile.Result) *reconcile.Condition {
	for i := range res.Conditions {
		if res.Conditions[i].Type == "CrossNodeIngress" {
			return &res.Conditions[i]
		}
	}
	return nil
}

func TestController_RemoteService_RoutesOverMesh(t *testing.T) {
	svc := remoteSvc()
	name := application.ContainerName(svc.Name, svc.Image, "")
	tests := []struct {
		name     string
		hostIP   string
		path     meshpath.Path
		wantDial string
		wantWhy  string
	}{
		{name: "mesh bound", hostIP: "10.181.0.2", path: meshpath.Path{Usable: true, Address: "10.181.0.2"}, wantDial: "10.181.0.2:32768"},
		{name: "public bind reachable via mesh", hostIP: "0.0.0.0", path: meshpath.Path{Usable: true, Address: "10.181.0.2"}, wantDial: "10.181.0.2:32768"},
		{name: "loopback awaits recreate", hostIP: "127.0.0.1", path: meshpath.Path{Usable: true, Address: "10.181.0.2"}, wantWhy: "loopback"},
		{name: "foreign interface", hostIP: "192.0.2.9", path: meshpath.Path{Usable: true, Address: "10.181.0.2"}, wantWhy: "192.0.2.9"},
		{name: "mesh down", hostIP: "127.0.0.1", path: meshpath.Path{Reason: "no recent WireGuard handshake"}, wantWhy: "handshake"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			remote := newFakeRuntime()
			remote.containers[name] = &docker.ContainerState{Name: name, Running: true, Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: 32768, HostIP: tt.hostIP}}}
			applier := &fakeApplier{}
			c := New(&fakeStore{services: []store.DesiredService{svc}}, newFakeRuntime(), applier,
				WithLogger(slog.New(slog.DiscardHandler)), WithLocalNodeID("node-1"),
				WithNodeUpstreams(fakeNodes{rt: remote, host: "10.181.0.2"}), WithMeshPaths(&fakePaths{path: tt.path}))
			res, err := c.Reconcile(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			cond := crossNodeCond(res)
			if tt.wantDial != "" {
				if cond != nil {
					t.Fatalf("CrossNodeIngress = %+v, want it cleared", cond)
				}
				if rp := proxyHandler(t, applier); rp.Upstreams[0].Dial != tt.wantDial {
					t.Fatalf("dial = %q, want %q", rp.Upstreams[0].Dial, tt.wantDial)
				}
				return
			}
			if len(applier.routes(t)) != 0 {
				t.Fatal("want no route while the mesh path is unusable")
			}
			if cond == nil || cond.Reason != "NoMeshIngressPath" || !strings.Contains(cond.Message, tt.wantWhy) {
				t.Fatalf("CrossNodeIngress = %+v, want NoMeshIngressPath mentioning %q", cond, tt.wantWhy)
			}
		})
	}
}

func TestController_RemoteService_ConditionClearsWhenMeshComesUp(t *testing.T) {
	svc := remoteSvc()
	name := application.ContainerName(svc.Name, svc.Image, "")
	remote := newFakeRuntime()
	remote.containers[name] = &docker.ContainerState{Name: name, Running: true, Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: 32768, HostIP: "10.181.0.2"}}}
	paths := &fakePaths{path: meshpath.Path{Reason: "node has not joined the mesh yet"}}
	applier := &fakeApplier{}
	c := New(&fakeStore{services: []store.DesiredService{svc}}, newFakeRuntime(), applier,
		WithLogger(slog.New(slog.DiscardHandler)), WithLocalNodeID("node-1"),
		WithNodeUpstreams(fakeNodes{rt: remote, host: "10.181.0.2"}), WithMeshPaths(paths))

	res, err := c.Reconcile(context.Background())
	if err != nil || crossNodeCond(res) == nil {
		t.Fatalf("mesh down: err=%v cond=%+v, want the condition set", err, crossNodeCond(res))
	}
	paths.path = meshpath.Path{Usable: true, Address: "10.181.0.2"}
	res, err = c.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cond := crossNodeCond(res); cond != nil {
		t.Fatalf("mesh up: CrossNodeIngress = %+v, want cleared", cond)
	}
	if rp := proxyHandler(t, applier); rp.Upstreams[0].Dial != "10.181.0.2:32768" {
		t.Fatalf("dial = %q", rp.Upstreams[0].Dial)
	}
}

func TestController_RemoteService_NotReadyStaysQuiet(t *testing.T) {
	svc := remoteSvc()
	remote := newFakeRuntime()
	st := &fakeStore{services: []store.DesiredService{svc}}
	c := New(st, newFakeRuntime(), &fakeApplier{}, WithLogger(slog.New(slog.DiscardHandler)), WithLocalNodeID("node-1"),
		WithNodeUpstreams(fakeNodes{rt: remote, host: "10.181.0.2"}),
		WithMeshPaths(&fakePaths{path: meshpath.Path{Usable: true, Address: "10.181.0.2"}}))
	res, err := c.Reconcile(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if cond := crossNodeCond(res); cond != nil {
		t.Fatalf("no container yet is a mid-deploy skip, got %+v", cond)
	}
}

// slowListRuntime fails listings while slow, like a node whose reads time out.
type slowListRuntime struct {
	*fakeRuntime
	slow bool
}

func (s *slowListRuntime) ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error) {
	if s.slow {
		return nil, docker.ErrNodeSlow
	}
	return s.fakeRuntime.ListByPrefix(ctx, prefix)
}

func TestController_RemoteService_SlowNodeKeepsLastRoute(t *testing.T) {
	svc := remoteSvc()
	name := application.ContainerName(svc.Name, svc.Image, "")
	remote := &slowListRuntime{fakeRuntime: newFakeRuntime()}
	remote.containers[name] = &docker.ContainerState{Name: name, Running: true, Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: 32768, HostIP: "10.181.0.2"}}}
	applier := &fakeApplier{}
	c := New(&fakeStore{services: []store.DesiredService{svc}}, newFakeRuntime(), applier,
		WithLogger(slog.New(slog.DiscardHandler)), WithLocalNodeID("node-1"),
		WithNodeUpstreams(fakeNodes{rt: remote, host: "10.181.0.2"}),
		WithMeshPaths(&fakePaths{path: meshpath.Path{Usable: true, Address: "10.181.0.2"}}))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	remote.slow = true
	remote.inspectErr[name] = docker.ErrNodeSlow
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if rp := proxyHandler(t, applier); rp.Upstreams[0].Dial != "10.181.0.2:32768" {
		t.Fatalf("dial = %q, want the last known backend while the node is slow", rp.Upstreams[0].Dial)
	}
}

// remoteAliasRuntime answers network lookups the way a node's agent does.
type remoteAliasRuntime struct {
	*fakeRuntime
	held       string
	downgraded bool
}

func (r *remoteAliasRuntime) NodeNetworkAliasesSupported() bool { return !r.downgraded }

func (r *remoteAliasRuntime) InspectContainerDetails(ctx context.Context, q docker.DetailQuery) ([]docker.ContainerDetail, error) {
	var out []docker.ContainerDetail
	for _, id := range q.IDs {
		networks, _ := r.NodeContainerNetworks(ctx, id)
		out = append(out, docker.ContainerDetail{ID: id, Networks: networks})
	}
	return out, nil
}

func (r *remoteAliasRuntime) NodeContainerNetworks(_ context.Context, id string) ([]docker.ContainerNetworkDetail, error) {
	alias := "nodes-web"
	if id == r.held {
		alias = "held.release"
	}
	return []docker.ContainerNetworkDetail{{Name: application.NetworkName("", "nodes-web"), Aliases: []string{alias}}}, nil
}

func (r *remoteAliasRuntime) NodeNetworkConnectAliased(context.Context, string, string, []string) error {
	return nil
}

// Giving a remote rollback target its names back moves its port, so the other release serves until then.
func TestController_RemoteRollback_HeldReleaseWithoutNamesWaits(t *testing.T) {
	now := time.Now()
	svc := remoteSvc()
	svc.AppID = "nodes-web"
	target, other := application.ContainerName(svc.Name, svc.Image, ""), application.ContainerName(svc.Name, "nginx:2", "")
	for _, tt := range []struct {
		name, held, want string
		dropOther        bool
		downgraded       bool
	}{
		{"names withheld", "target", "10.181.0.2:32002", false, false},
		{"names restored", "", "10.181.0.2:32001", false, false},
		{"nothing else serves", "target", "10.181.0.2:32001", true, false},
		{"names withheld, agent lost alias support", "target", "10.181.0.2:32002", false, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			remote := newFakeRuntime()
			seed := func(id, name string, port int, created time.Time) {
				remote.containers[name] = &docker.ContainerState{ID: id, Name: name, Running: true, Created: created, Labels: map[string]string{spec.InstanceLabelKey: "cp-1"}, Ports: []docker.PortBinding{{ContainerPort: 80, HostPort: port, HostIP: "10.181.0.2"}}}
			}
			seed("target", target, 32001, now.Add(-2*time.Hour))
			if !tt.dropOther {
				seed("other", other, 32002, now.Add(-time.Hour))
			}
			st := &fakeStore{services: []store.DesiredService{svc}, attempts: map[string][]store.DeployAttempt{svc.Name: {attemptAt(svc.Image, now.Add(-time.Second))}}}
			applier := &fakeApplier{}
			c := New(st, newFakeRuntime(), applier, WithLogger(slog.New(slog.DiscardHandler)), WithLocalNodeID("node-1"),
				WithNodeUpstreams(fakeNodes{rt: &remoteAliasRuntime{fakeRuntime: remote, held: tt.held, downgraded: tt.downgraded}, host: "10.181.0.2"}),
				WithMeshPaths(&fakePaths{path: meshpath.Path{Usable: true, Address: "10.181.0.2"}}))
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := proxyHandler(t, applier).Upstreams[0].Dial; got != tt.want {
				t.Errorf("dial = %s, want %s", got, tt.want)
			}
		})
	}
}
