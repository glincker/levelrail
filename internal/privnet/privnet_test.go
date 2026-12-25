package privnet

import (
	"context"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

func TestEvaluate(t *testing.T) {
	apps := []App{{ID: "a", ProjectID: "p"}, {ID: "b", ProjectID: "p"}, {ID: "c", ProjectID: "p"}, {ID: "d", ProjectID: "q"}}
	nets := []Network{
		{ID: "n1", Name: "front", Members: []string{"a", "b"}},
		{ID: "n2", Name: "back", Members: []string{"c"}},
	}
	cases := []struct {
		name  string
		rules []Rule
		a, b  string
		want  bool
		via   string
	}{
		{"same network", nil, "a", "b", true, ViaNetwork},
		{"different networks blocked", nil, "a", "c", false, ViaNone},
		{"rule allows", []Rule{{ID: "r1", From: "c", To: "a"}}, "a", "c", true, ViaRule},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var got *Edge
			for _, e := range Evaluate(apps, nets, tc.rules) {
				if e.A == tc.a && e.B == tc.b {
					e := e
					got = &e
				}
			}
			if got == nil {
				t.Fatalf("no edge for %s-%s", tc.a, tc.b)
			}
			if got.Allowed != tc.want || got.Via != tc.via {
				t.Fatalf("edge = %+v, want allowed=%v via=%q", *got, tc.want, tc.via)
			}
		})
	}
}

func TestEvaluateDefaultDenyNeedsRule(t *testing.T) {
	apps := []App{{ID: "a"}, {ID: "b"}}
	nets := []Network{{ID: "n", Name: "vpc", DefaultDeny: true, Members: []string{"a", "b"}}}
	if e := Evaluate(apps, nets, nil); len(e) != 1 || e[0].Allowed {
		t.Fatalf("default-deny members must be blocked, got %+v", e)
	}
	if e := Evaluate(apps, nets, []Rule{{ID: "r", From: "a", To: "b"}}); len(e) != 1 || !e[0].Allowed {
		t.Fatalf("rule must allow, got %+v", e)
	}
}

func TestMeshHidden(t *testing.T) {
	nets := []Network{{ID: "n", DefaultDeny: true, Members: []string{"a", "b"}}}
	h := MeshHidden(nets, []Rule{{ID: "r", From: "a", To: "x"}})
	if h["a"] || !h["b"] {
		t.Fatalf("hidden = %v, want only b", h)
	}
}

type fakeSource struct {
	apps  []store.App
	nets  []store.PrivateNetwork
	rules []store.PrivateNetworkRule
	svcs  []store.DesiredService
}

func (f fakeSource) ListDesiredServices(context.Context) ([]store.DesiredService, error) {
	return f.svcs, nil
}

func (f fakeSource) ListApps(context.Context) ([]store.App, error) { return f.apps, nil }
func (f fakeSource) ListPrivateNetworks(context.Context) ([]store.PrivateNetwork, error) {
	return f.nets, nil
}
func (f fakeSource) ListPrivateNetworkRules(context.Context) ([]store.PrivateNetworkRule, error) {
	return f.rules, nil
}

type fakeRuntime struct {
	containers []docker.ContainerState
	networks   map[string]bool
	removed    []string
}

func (f *fakeRuntime) EnsureNetwork(_ context.Context, name string) (string, error) {
	f.networks[name] = true
	return name, nil
}
func (f *fakeRuntime) RemoveNetwork(_ context.Context, name string) error {
	delete(f.networks, name)
	f.removed = append(f.removed, name)
	return nil
}
func (f *fakeRuntime) ListNetworksByPrefix(context.Context, string) ([]docker.NetworkInfo, error) {
	var out []docker.NetworkInfo
	for n := range f.networks {
		out = append(out, docker.NetworkInfo{Name: n})
	}
	return out, nil
}
func (f *fakeRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return f.containers, nil
}
func (f *fakeRuntime) NetworkConnect(_ context.Context, network, id string) error {
	for i := range f.containers {
		if f.containers[i].ID == id {
			f.containers[i].Networks = append(f.containers[i].Networks, docker.ContainerNetwork{Name: network})
		}
	}
	return nil
}
func (f *fakeRuntime) NetworkDisconnect(_ context.Context, network, id string, _ bool) error {
	for i := range f.containers {
		if f.containers[i].ID != id {
			continue
		}
		kept := f.containers[i].Networks[:0]
		for _, n := range f.containers[i].Networks {
			if n.Name != network {
				kept = append(kept, n)
			}
		}
		f.containers[i].Networks = kept
	}
	return nil
}

func ctr(id, app string) docker.ContainerState {
	return docker.ContainerState{ID: id, Running: true, Networks: []docker.ContainerNetwork{{Name: "t-app-" + app}}}
}

func TestControllerIsolatesUntilRuleAllows(t *testing.T) {
	rt := &fakeRuntime{networks: map[string]bool{}, containers: []docker.ContainerState{ctr("c1", "a"), ctr("c2", "b")}}
	src := fakeSource{
		apps: []store.App{{ID: "a", Name: "a"}, {ID: "b", Name: "b"}},
		nets: []store.PrivateNetwork{
			{ID: "n1", Name: "one", Members: []string{"a"}},
			{ID: "n2", Name: "two", Members: []string{"b"}},
		},
	}
	c := NewController(&src, rt, "t", "")
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	apps := src.apps
	if SharedNetworks("t", apps, rt.containers)[PairKey("a", "b")] {
		t.Fatal("apps in different networks must not share a Docker network")
	}

	src.rules = []store.PrivateNetworkRule{{ID: "r1", FromApp: "a", ToApp: "b"}}
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !SharedNetworks("t", apps, rt.containers)[PairKey("a", "b")] {
		t.Fatal("rule must connect both apps")
	}

	src.rules = nil
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if SharedNetworks("t", apps, rt.containers)[PairKey("a", "b")] {
		t.Fatal("removing the rule must disconnect the apps")
	}
	if len(rt.removed) != 1 || rt.removed[0] != "t-pl-r1" {
		t.Fatalf("removed = %v, want the rule network", rt.removed)
	}
}

type aliasRuntime struct {
	*fakeRuntime
	aliases  map[string][]string
	connects int
}

func (f *aliasRuntime) NetworkAliases(_ context.Context, network, id string) ([]string, error) {
	return f.aliases[network+"/"+id], nil
}

func (f *aliasRuntime) NetworkConnectAliased(ctx context.Context, network, id string, aliases []string) error {
	f.connects++
	f.aliases[network+"/"+id] = append([]string{id}, aliases...)
	return f.NetworkConnect(ctx, network, id)
}

func TestControllerAliasesMembersAndRepairsOnce(t *testing.T) {
	stack := func(id, app, name string) docker.ContainerState {
		c := ctr(id, app)
		c.Name = name
		return c
	}
	old := stack("c1", "kafka", "kafka-kafka-1-0123abcd")
	old.Networks = append(old.Networks, docker.ContainerNetwork{Name: "t-pn-n1"})
	rt := &aliasRuntime{aliases: map[string][]string{}, fakeRuntime: &fakeRuntime{networks: map[string]bool{}, containers: []docker.ContainerState{
		old,
		stack("c2", "kafka", "kafka-ui-0123abcd"),
		stack("c3", "other", "other-ui-0123abcd-r1"),
		stack("c4", "other", "job-other-ui-run1"),
	}}}
	src := fakeSource{
		apps: []store.App{{ID: "kafka", Name: "kafka"}, {ID: "other", Name: "other"}},
		nets: []store.PrivateNetwork{{ID: "n1", Name: "data", Members: []string{"kafka", "other"}}},
		svcs: []store.DesiredService{
			{Name: "kafka-kafka-1", AppID: "kafka"},
			{Name: "kafka-ui", AppID: "kafka"},
			{Name: "other-ui", AppID: "other"},
		},
	}
	c := NewController(&src, rt, "t", "")
	for range 2 {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string]string{"c1": "c1,kafka,kafka-1", "c2": "c2,kafka", "c3": "c3,other", "c4": ""}
	for id, w := range want {
		if got := strings.Join(rt.aliases["t-pn-n1/"+id], ","); got != w {
			t.Errorf("aliases of %s = %q, want %q", id, got, w)
		}
	}
	if rt.connects != 3 {
		t.Errorf("aliased connects = %d, want 3 (one per service container, no churn)", rt.connects)
	}
	if got := Names([]string{"kafka", "other"}, src.apps, src.svcs).App("kafka"); strings.Join(got, ",") != "kafka,kafka-1" {
		t.Errorf("names = %v", got)
	}
}

func TestNamesWithholdsCollisions(t *testing.T) {
	apps := []store.App{{ID: "db", Name: "db"}, {ID: "shop", Name: "shop"}, {ID: "db-orders", Name: "db-orders"}, {ID: "web", Name: "web"}, {ID: "far", Name: "far"}}
	base := []store.DesiredService{
		{Name: "db", AppID: "db"},
		{Name: "shop-api", AppID: "shop"},
		{Name: "db-orders", AppID: "db-orders"},
		{Name: "web", AppID: "web"},
		{Name: "far", AppID: "far"},
	}
	members := []string{"db", "shop", "db-orders", "web"}
	cases := []struct {
		name                   string
		extra                  []store.DesiredService
		app, published, denied string
	}{
		{"app name with no other claim", nil, "db", "db", ""},
		{"app name is a member sibling key", []store.DesiredService{{Name: "shop-db", AppID: "shop"}}, "db", "", "db"},
		{"sibling key is a member app name", []store.DesiredService{{Name: "shop-db", AppID: "shop"}}, "shop", "shop,api", "db"},
		{"app name is an unprefixed member service", []store.DesiredService{{Name: "web", AppID: "shop"}}, "web", "", "web"},
		{"managed database form", nil, "db-orders", "", "db-orders"},
		{"stack key in database form", []store.DesiredService{{Name: "shop-db-main", AppID: "shop"}}, "shop", "shop,api", "db-main"},
		{"app name is a member extra dns name", []store.DesiredService{{Name: "shop-x", AppID: "shop", InternalDNSNames: []string{"web"}}}, "web", "", "web"},
		{"app name is an outside extra dns name", []store.DesiredService{{Name: "far-x", AppID: "far", InternalDNSNames: []string{"web"}}}, "web", "", "web"},
		{"stack key is an outside app name", []store.DesiredService{{Name: "shop-far", AppID: "shop"}}, "shop", "shop,api", "far"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			set := Names(members, apps, append(append([]store.DesiredService{}, base...), tc.extra...))
			if got := strings.Join(set.App(tc.app), ","); got != tc.published {
				t.Errorf("published = %q, want %q", got, tc.published)
			}
			if got := strings.Join(set.Withheld(tc.app), ","); got != tc.denied {
				t.Errorf("withheld = %q, want %q", got, tc.denied)
			}
		})
	}
}

func TestControllerDropsAliasThatBecameTaken(t *testing.T) {
	web := ctr("c1", "web")
	web.Name = "web-0123abcd"
	web.Networks = append(web.Networks, docker.ContainerNetwork{Name: "t-pn-n1"})
	rt := &aliasRuntime{aliases: map[string][]string{"t-pn-n1/c1": {"c1", "web"}}, fakeRuntime: &fakeRuntime{networks: map[string]bool{}, containers: []docker.ContainerState{web}}}
	src := fakeSource{
		apps: []store.App{{ID: "web", Name: "web"}, {ID: "far", Name: "far"}},
		nets: []store.PrivateNetwork{{ID: "n1", Name: "data", Members: []string{"web"}}},
		svcs: []store.DesiredService{{Name: "web", AppID: "web"}, {Name: "far", AppID: "far", InternalDNSNames: []string{"web"}}},
	}
	c := NewController(&src, &dropAliases{rt}, "t", "")
	for range 2 {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if got := rt.aliases["t-pn-n1/c1"]; len(got) != 0 {
		t.Fatalf("aliases = %v, want none", got)
	}
	if !attached(rt.containers[0], "t-pn-n1") {
		t.Fatal("member must stay attached")
	}
}

// dropAliases forgets endpoint aliases on disconnect, as Docker does.
type dropAliases struct{ *aliasRuntime }

func (d *dropAliases) NetworkDisconnect(ctx context.Context, network, id string, force bool) error {
	delete(d.aliases, network+"/"+id)
	return d.aliasRuntime.NetworkDisconnect(ctx, network, id, force)
}

func TestNamesPublishesExtraDNSNamesAsAliases(t *testing.T) {
	apps := []store.App{{ID: "a1", Name: "web"}, {ID: "a2", Name: "api"}}
	services := []store.DesiredService{
		{Name: "web", AppID: "a1", InternalDNSNames: []string{"db", "cache"}},
		{Name: "api", AppID: "a2", InternalDNSNames: []string{"cache"}},
	}
	set := Names([]string{"a1", "a2"}, apps, services)
	if got := strings.Join(set.App("a1"), ","); got != "web,db" {
		t.Errorf("a1 names = %s, want web,db (cache is claimed by both apps)", got)
	}
	if got := strings.Join(set.Withheld("a1"), ","); got != "cache" {
		t.Errorf("a1 withheld = %s, want cache", got)
	}
}

func TestControllerLeavesHeldReleaseWithoutNames(t *testing.T) {
	held, current := ctr("c1", "web"), ctr("c2", "web")
	held.Name, current.Name = "web-0123abcd", "web-4567abcd"
	held.Networks = append(held.Networks, docker.ContainerNetwork{Name: "t-pn-n1"})
	rt := &aliasRuntime{
		aliases:     map[string][]string{"t-app-web/c1": {"held.release"}, "t-app-web/c2": {"web"}, "t-pn-n1/c1": {"web"}},
		fakeRuntime: &fakeRuntime{networks: map[string]bool{}, containers: []docker.ContainerState{held, current}},
	}
	src := fakeSource{
		apps: []store.App{{ID: "web", Name: "web"}},
		nets: []store.PrivateNetwork{{ID: "n1", Name: "data", Members: []string{"web"}}},
		svcs: []store.DesiredService{{Name: "web", AppID: "web"}},
	}
	if _, err := NewController(&src, &dropAliases{rt}, "t", "").Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rt.aliases["t-pn-n1/c1"]; len(got) != 0 {
		t.Errorf("held release aliases = %v, want none", got)
	}
	if got := strings.Join(rt.aliases["t-pn-n1/c2"], ","); got != "c2,web" {
		t.Errorf("current release aliases = %q", got)
	}
}

func TestControllerKeepsUnknownContainersAndNetworksWhileHeld(t *testing.T) {
	member, known := ctr("c1", "unknown"), ctr("c2", "a")
	known.Networks = append(known.Networks, docker.ContainerNetwork{Name: "t-pl-old"})
	member.Networks = append(member.Networks, docker.ContainerNetwork{Name: "t-pl-old"})
	rt := &fakeRuntime{networks: map[string]bool{"t-pl-old": true}, containers: []docker.ContainerState{member, known}}
	src := fakeSource{apps: []store.App{{ID: "a", Name: "a"}}}
	why := "a restore waits"
	c := NewController(&src, rt, "t", "").WithHold(func() string { return why })
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rt.removed) != 0 || len(rt.containers[0].Networks) != 2 {
		t.Fatalf("removed = %v, networks = %v while held", rt.removed, rt.containers[0].Networks)
	}
	if len(rt.containers[1].Networks) != 1 {
		t.Fatalf("networks = %v, want a known app off the network it is no longer part of", rt.containers[1].Networks)
	}
	why = ""
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(rt.removed) != 1 || len(rt.containers[0].Networks) != 1 {
		t.Fatalf("removed = %v, networks = %v after the hold ended", rt.removed, rt.containers[0].Networks)
	}
}
