package application

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// userNetRuntime adds compose networks to fakeRuntime and shows them on InspectByName.
type userNetRuntime struct {
	*fakeRuntime
	ensured    []docker.UserNetwork
	ensureErr  error
	connectErr error
}

func (r *userNetRuntime) EnsureUserNetwork(_ context.Context, n docker.UserNetwork) error {
	r.ensured = append(r.ensured, n)
	return r.ensureErr
}

func (r *userNetRuntime) ConnectUserNetwork(_ context.Context, name, id string, aliases []string, ipv4 string) error {
	if r.connectErr != nil {
		return r.connectErr
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.callOrder = append(r.callOrder, "join:"+name+" "+strings.Join(aliases, ",")+" "+ipv4)
	for _, cs := range r.containers {
		if cs.ID == id {
			cs.Networks = append(cs.Networks, docker.ContainerNetwork{Name: name, IPAddress: ipv4})
		}
	}
	return nil
}

func (r *userNetRuntime) joins() int {
	n := 0
	for _, c := range r.callOrder {
		if strings.HasPrefix(c, "join:") {
			n++
		}
	}
	return n
}

func (r *userNetRuntime) running() []string {
	var out []string
	for _, cs := range r.containers {
		if cs.Running {
			out = append(out, cs.Image)
		}
	}
	return out
}

// A held release must not answer to its compose aliases, and gets them back on rollback.
func TestUserNetworks_HeldReleaseDropsAndRegainsAliases(t *testing.T) {
	rt := &userNetRuntime{fakeRuntime: newFakeRuntime(0)}
	c := New("web", &fakeStore{}, rt)
	svc := networkedService("img:v1", "10.99.1.5")
	lan := userNetworkName(c.networkPrefix, svc.AppID, svc.Runtime.Networks[0])
	cs := docker.ContainerState{ID: "c1", Name: "web-v1", Networks: []docker.ContainerNetwork{{Name: lan}}}
	for _, named := range []bool{false, true} {
		if err := c.setUserNetworkNames(context.Background(), cs, svc, named); err != nil {
			t.Fatal(err)
		}
	}
	want := []string{"join:" + lan + "  ", "join:" + lan + " front 10.99.1.5"}
	if !slices.Equal(rt.callOrder, want) {
		t.Errorf("calls = %q, want %q", rt.callOrder, want)
	}
}

func networkedService(image, address string) *store.DesiredService {
	return &store.DesiredService{Name: "web", AppID: "shop", Image: image, Replicas: 1, Runtime: &appspec.RuntimeOptions{
		Networks: []appspec.ServiceNetwork{{Name: "lan", Subnet: "10.99.1.0/24", IPv4Address: address, Aliases: []string{"front"}}},
	}}
}

func TestUserNetworks_CreateJoinsBeforeStartAndReattaches(t *testing.T) {
	ctx := context.Background()
	desired := networkedService("app:1", "10.99.1.10")
	rt := &userNetRuntime{fakeRuntime: newFakeRuntime(0), connectErr: errors.New("connect failed")}
	c := New("web", &fakeStore{svc: desired}, rt, WithInstanceID("inst-a"))
	name := userNetworkName("", "shop", desired.Runtime.Networks[0])

	// Half done: the container exists but cannot join, so it never starts and is removed.
	if _, err := c.Reconcile(ctx); err == nil || !strings.Contains(err.Error(), "networks.lan") {
		t.Fatalf("Reconcile() error = %v, want one naming networks.lan", err)
	}
	if rt.count() != 0 || rt.startCalls != 0 {
		t.Fatalf("containers = %v, starts = %d, want none", rt.names(), rt.startCalls)
	}

	rt.connectErr = nil
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatalf("Reconcile() after the failure error = %v", err)
	}
	if got := rt.running(); !slices.Equal(got, []string{"app:1"}) || rt.joins() != 1 {
		t.Fatalf("running = %v, joins = %d, want app:1 joined once", got, rt.joins())
	}
	n := rt.ensured[len(rt.ensured)-1]
	if n.Name != name || n.Subnet != "10.99.1.0/24" || userNetworkOwner(n.Labels) != "shop" || n.Labels[appspec.InstanceLabelKey] != "inst-a" {
		t.Errorf("ensured %+v, want %s owned by shop on inst-a", n, name)
	}

	if want := "join:" + name + " front 10.99.1.10"; !slices.Contains(rt.callOrder, want) {
		t.Errorf("calls = %v, want %q", rt.callOrder, want)
	}

	// Steady state makes no Docker network call.
	before := len(rt.ensured)
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if len(rt.ensured) != before || rt.joins() != 1 {
		t.Errorf("steady pass made network calls: ensured %d to %d, joins %d", before, len(rt.ensured), rt.joins())
	}

	// A lost membership is restored without a new container.
	for _, cs := range rt.containers {
		cs.Networks = nil
	}
	creates := rt.createCalls
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	if rt.joins() != 2 || rt.createCalls != creates {
		t.Errorf("joins = %d, creates %d to %d, want one more join and no create", rt.joins(), creates, rt.createCalls)
	}
}

func TestUserNetworks_StaticAddressStopsOldReleaseFirst(t *testing.T) {
	ctx := context.Background()
	st := &fakeStore{svc: networkedService("app:1", "10.99.1.10")}
	rt := &userNetRuntime{fakeRuntime: newFakeRuntime(0)}
	c := New("web", st, rt, WithInstanceID("inst-a"))
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}

	// A refused network leaves the serving release up.
	st.svc = networkedService("app:2", "10.99.1.10")
	rt.ensureErr = docker.ErrUserNetworkRefused
	if _, err := c.Reconcile(ctx); !errors.Is(err, docker.ErrUserNetworkRefused) {
		t.Fatalf("Reconcile() error = %v, want ErrUserNetworkRefused", err)
	}
	if got := rt.running(); !slices.Equal(got, []string{"app:1"}) {
		t.Fatalf("running = %v, want the old release", got)
	}

	rt.ensureErr = nil
	for range 3 {
		if _, err := c.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if got := rt.running(); !slices.Equal(got, []string{"app:2"}) || rt.overlapStarts != 0 {
		t.Errorf("running = %v, overlapping starts = %d, want only app:2 and 0", got, rt.overlapStarts)
	}
}

// Every kind of deploy reports a refusal under the one reason the networks API reads,
// and leaves the serving release up.
func TestUserNetworks_RefusalReasonOnEveryDeployPath(t *testing.T) {
	ctx := context.Background()
	const address = "10.99.1.10"
	lan := userNetworkName("", "shop", networkedService("", "").Runtime.Networks[0])
	subnetRefused := func(rt *userNetRuntime) { rt.ensureErr = docker.ErrUserNetworkRefused }
	hold := func(container, network string) func(*userNetRuntime) {
		return func(rt *userNetRuntime) {
			rt.seed(container, true)
			rt.containers[container].Image = "holder"
			rt.containers[container].Networks = []docker.ContainerNetwork{{Name: network, IPAddress: address}}
		}
	}
	otherService := hold("db-0123456789ab", lan)
	for _, tt := range []struct {
		name, address, strategy string
		first                   bool
		block                   func(*userNetRuntime)
		want                    string // "" when the deploy goes through
	}{
		{name: "first, subnet", first: true, block: subnetRefused, want: "network refused"},
		{name: "blue-green, subnet", block: subnetRefused, want: "network refused"},
		{name: "stop-first, subnet", address: address, block: subnetRefused, want: "network refused"},
		{name: "recreate, subnet", strategy: strategyRecreate, block: subnetRefused, want: "network refused"},
		{name: "first, address taken", address: address, first: true, block: otherService, want: "ipv4_address " + address},
		{name: "stop-first, address taken", address: address, block: otherService, want: "ipv4_address " + address},
		{name: "recreate, address taken", address: address, strategy: strategyRecreate, block: otherService, want: "ipv4_address " + address},
		{name: "stop-first, address taken by own worker", address: address, block: hold("web"+processSep+"jobs-0123456789ab", lan), want: "ipv4_address " + address},
		{name: "same address on another network", address: address, block: hold("db-0123456789ab", "other-net")},
	} {
		t.Run(tt.name, func(t *testing.T) {
			release := func(image string) *store.DesiredService {
				d := networkedService(image, tt.address)
				d.Strategy = tt.strategy
				return d
			}
			st := &fakeStore{svc: release("app:1")}
			rt := &userNetRuntime{fakeRuntime: newFakeRuntime(0)}
			c := New("web", st, rt, WithInstanceID("inst-a"))
			if !tt.first {
				if _, err := c.Reconcile(ctx); err != nil {
					t.Fatal(err)
				}
			}
			tt.block(rt)
			before := rt.running()
			slices.Sort(before)
			st.svc = release("app:2")
			res, err := c.Reconcile(ctx)
			after := rt.running()
			slices.Sort(after)
			if tt.want == "" {
				if err != nil || !slices.Contains(after, "app:2") {
					t.Fatalf("Reconcile() error = %v, running %v, want app:2 up", err, after)
				}
				return
			}
			if !errors.Is(err, docker.ErrUserNetworkRefused) {
				t.Fatalf("Reconcile() error = %v, want ErrUserNetworkRefused", err)
			}
			cond := conditionOf(t, res)
			if cond.Reason != "EnsureNetworkFailed" || !strings.Contains(cond.Message, tt.want) || strings.Contains(cond.Message, "0123456789ab") {
				t.Errorf("condition = %+v, want EnsureNetworkFailed with %q and no container name", cond, tt.want)
			}
			if !slices.Equal(after, before) || rt.stopCalls != 0 {
				t.Errorf("running = %v, stops = %d, want %v untouched", after, rt.stopCalls, before)
			}
		})
	}
}

// The serving container must stay until the networks of its replacement exist.
func TestUserNetworks_OptionsDriftKeepsServingWhenNetworkIsRefused(t *testing.T) {
	ctx := context.Background()
	st := &fakeStore{svc: networkedService("app:1", "")}
	rt := &userNetRuntime{fakeRuntime: newFakeRuntime(0)}
	c := New("web", st, rt, WithInstanceID("inst-a"))
	if _, err := c.Reconcile(ctx); err != nil {
		t.Fatal(err)
	}
	names := rt.names()

	moved := networkedService("app:1", "")
	moved.Runtime.Networks[0].Subnet = "10.99.2.0/24"
	st.svc = moved
	rt.ensureErr = docker.ErrUserNetworkRefused
	if _, err := c.Reconcile(ctx); !errors.Is(err, docker.ErrUserNetworkRefused) {
		t.Fatalf("Reconcile() error = %v, want ErrUserNetworkRefused", err)
	}
	if got := rt.running(); !slices.Equal(got, []string{"app:1"}) || !slices.Equal(rt.names(), names) || rt.createCalls != 1 {
		t.Fatalf("running = %v, names = %v, creates = %d, want the first container untouched", got, rt.names(), rt.createCalls)
	}

	rt.ensureErr = nil
	for range 2 {
		if _, err := c.Reconcile(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if want := userNetworkName("", "shop", moved.Runtime.Networks[0]); rt.createCalls != 2 || !strings.Contains(strings.Join(rt.callOrder, "\n"), "join:"+want) {
		t.Errorf("creates = %d, calls = %v, want one recreate on %s", rt.createCalls, rt.callOrder, want)
	}
}

// overlapRuntime refuses a network while an existing one overlaps it, as Docker does.
type overlapRuntime struct {
	*adminRuntime
	ensured []docker.UserNetwork
}

func (r *overlapRuntime) ConnectUserNetwork(context.Context, string, string, []string, string) error {
	return nil
}

func (r *overlapRuntime) EnsureUserNetwork(_ context.Context, n docker.UserNetwork) error {
	for _, d := range r.details {
		if !slices.Contains(r.removed, d.Name) && overlapsSubnet(d.Subnets, n.Subnet) {
			return docker.ErrUserNetworkRefused
		}
	}
	r.ensured = append(r.ensured, n)
	return nil
}

type listingStore struct {
	*fakeStore
	services []store.DesiredService
	listErr  error
}

func (s *listingStore) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return s.services, s.listErr
}

func TestUserNetworks_ReplacesOwnStaleOverlap(t *testing.T) {
	was := networkedService("app:1", "").Runtime.Networks[0]
	labels := func(instance, app string) map[string]string {
		return (&Controller{instanceID: instance}).userNetwork(app, was).Labels
	}
	own := labels("inst-a", "shop")
	oldName := userNetworkName("", "shop", was)
	tests := []struct {
		name     string
		labels   map[string]string
		attached int
		declared bool
		listErr  error
		want     string
		oldRange string
	}{
		{name: "own and unused", labels: own},
		{name: "gateway change while attached", labels: own, attached: 1, want: "gateway (or name) cannot change"},
		{name: "wider range still attached", labels: own, attached: 1, oldRange: "10.0.0.0/8", want: "does not overlap"},
		{name: "declared by another service", labels: own, declared: true, want: "refused"},
		{name: "another app", labels: labels("inst-a", "blog"), want: "refused"},
		{name: "another instance", labels: labels("inst-b", "shop"), want: "refused"},
		{name: "no instance label", labels: labels("", "shop"), want: "refused"},
		{name: "services unknown", labels: own, listErr: errors.New("db down"), want: "db down"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			desired := networkedService("app:2", "")
			desired.Runtime.Networks[0].Gateway = "10.99.1.254"
			st := &listingStore{fakeStore: &fakeStore{svc: desired}, services: []store.DesiredService{*desired}, listErr: tt.listErr}
			if tt.declared {
				st.services = append(st.services, *networkedService("api:1", ""))
			}
			rt := &overlapRuntime{adminRuntime: &adminRuntime{fakeRuntime: newFakeRuntime(0), details: []docker.NetworkDetail{
				{Name: oldName, Labels: tt.labels, Subnets: []string{cmp.Or(tt.oldRange, was.Subnet)}, Attached: tt.attached},
			}}}
			c := New("web", st, rt, WithInstanceID("inst-a"))
			err := c.ensureUserNetworks(context.Background(), desired)
			if tt.want == "" {
				if err != nil || !slices.Equal(rt.removed, []string{oldName}) || len(rt.ensured) != 1 {
					t.Fatalf("error = %v, removed %v, created %v, want the old network replaced", err, rt.removed, rt.ensured)
				}
				return
			}
			if !errors.Is(err, docker.ErrUserNetworkRefused) || !strings.Contains(err.Error(), tt.want) || len(rt.removed) != 0 {
				t.Errorf("error = %v, removed %v, want %q and nothing removed", err, rt.removed, tt.want)
			}
		})
	}
}

func TestUserNetworks_Refusals(t *testing.T) {
	tests := []struct {
		name string
		edit func(*store.DesiredService)
		rt   func(*userNetRuntime) docker.Runtime
		want string
	}{
		{"remote node", func(d *store.DesiredService) { d.NodeID = "node-b" }, nil, `remote node "node-b"`},
		{"runtime without support", nil, func(r *userNetRuntime) docker.Runtime { return r.fakeRuntime }, "not supported on this node"},
		{"no app", func(d *store.DesiredService) { d.AppID = "" }, nil, "no app"},
		{"replicas", func(d *store.DesiredService) { d.Replicas = 2 }, nil, "one replica"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			desired := networkedService("app:1", "10.99.1.10")
			if tt.edit != nil {
				tt.edit(desired)
			}
			fake := &userNetRuntime{fakeRuntime: newFakeRuntime(0)}
			var rt docker.Runtime = fake
			if tt.rt != nil {
				rt = tt.rt(fake)
			}
			_, err := New("web", &fakeStore{svc: desired}, rt).Reconcile(context.Background())
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("Reconcile() error = %v, want %q", err, tt.want)
			}
			if fake.createCalls != 0 || len(fake.ensured) != 0 {
				t.Errorf("creates = %d, networks = %v, want none", fake.createCalls, fake.ensured)
			}
		})
	}
}

func TestUserNetworks_ServiceWithoutNetworksIsUntouched(t *testing.T) {
	desired := &store.DesiredService{Name: "web", AppID: "shop", Image: "app:1", Replicas: 1}
	rt := &userNetRuntime{fakeRuntime: newFakeRuntime(0)}
	c := New("web", &fakeStore{svc: desired}, rt)
	for range 2 {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if len(rt.ensured) != 0 || rt.joins() != 0 || rt.createCalls != 1 {
		t.Errorf("ensured = %v, joins = %d, creates = %d, want 0, 0, 1", rt.ensured, rt.joins(), rt.createCalls)
	}
}

func TestWorkerRuntime_DropsAddressAndAliases(t *testing.T) {
	web := networkedService("app:1", "10.99.1.10").Runtime
	got := workerRuntime(web).Networks[0]
	if got.IPv4Address != "" || got.Aliases != nil || got.Subnet != "10.99.1.0/24" {
		t.Errorf("worker network = %+v, want membership only", got)
	}
	if n := web.Networks[0]; n.IPv4Address == "" || len(n.Aliases) != 1 {
		t.Errorf("web network changed to %+v", n)
	}
}

func TestUserNetworkName_IsPerAppAndSubnet(t *testing.T) {
	n := appspec.ServiceNetwork{Name: "lan", Subnet: "10.99.1.0/24"}
	base := userNetworkName("lr", "shop", n)
	edited := n
	edited.Subnet = "10.99.2.0/24"
	if base == userNetworkName("lr", "blog", n) || base == userNetworkName("lr", "shop", edited) {
		t.Errorf("name %q is shared across apps or subnets", base)
	}
	n.IPv4Address, n.Aliases = "10.99.1.9", []string{"a"}
	if got := userNetworkName("lr", "shop", n); got != base {
		t.Errorf("members disagree on the name: %q and %q", got, base)
	}
}
