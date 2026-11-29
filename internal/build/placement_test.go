package build

import (
	"context"
	"errors"
	"reflect"
	"testing"
)

func pnode(id string, mut func(*NodeInfo)) NodeInfo {
	n := NodeInfo{ID: id, Name: id, AcceptsBuildWorkloads: true, Online: true, Arch: "linux/amd64", SlotsTotal: 2}
	if mut != nil {
		mut(&n)
	}
	return n
}

func TestPlacementDefaultsKeepDecisions(t *testing.T) {
	nodes := []NodeInfo{pnode("b", nil), pnode("a", func(n *NodeInfo) { n.SlotsUsed = 1 }), pnode("c", func(n *NodeInfo) { n.Online = false })}
	local := NodeInfo{Name: "control plane", Local: true, Online: true, AcceptsBuildWorkloads: true}
	nodeSets := [][]NodeInfo{nodes, append([]NodeInfo{local}, nodes...), nil, {local}}
	queries := []Query{{}, {TargetArch: "linux/arm64"}, {Preferred: "b"}, {Pinned: "a"}, {Pinned: "c"}, {Mode: ModeControlPlane}, {Labels: map[string]string{"gpu": ""}}, {LastNode: "a"}}
	for _, strat := range []Strategy{StrategyFirst, StrategyLeastLoaded, StrategySticky} {
		for _, set := range nodeSets {
			for _, q := range queries {
				base := Policy{Strategy: strat}
				explicit := Policy{Strategy: strat, ControlPlane: ControlPlaneLastResort, PlacementOrder: []string{}}
				if got, want := ChooseBuildNode(set, q, explicit), chooseBuildNode(set, q, base); !reflect.DeepEqual(got, want) {
					t.Fatalf("%s %+v: explicit defaults %+v differ from the unwrapped choice %+v", strat, q, got, want)
				}
			}
		}
	}
}

func TestPlacementOrderAndDefault(t *testing.T) {
	mac := pnode("mac", func(n *NodeInfo) { n.Arch = "darwin/arm64" })
	cloud := pnode("cloud", nil)
	lin := pnode("lin", nil)
	tests := []struct {
		name  string
		nodes []NodeInfo
		q     Query
		p     Policy
		want  string
	}{
		{"order picks first", []NodeInfo{cloud, lin}, Query{}, Policy{PlacementOrder: []string{"lin", "cloud"}}, "lin"},
		{"order picks first first strategy", []NodeInfo{cloud, lin}, Query{}, Policy{Strategy: StrategyFirst, PlacementOrder: []string{"lin", "cloud"}}, "lin"},
		{"offline first falls to second", []NodeInfo{cloud, pnode("lin", func(n *NodeInfo) { n.Online = false })}, Query{}, Policy{PlacementOrder: []string{"lin", "cloud"}}, "cloud"},
		{"capacity full falls to second", []NodeInfo{cloud, pnode("lin", func(n *NodeInfo) { n.SlotsUsed = 2 })}, Query{}, Policy{PlacementOrder: []string{"lin", "cloud"}}, "cloud"},
		{"arch mismatch skips mac", []NodeInfo{mac, cloud}, Query{TargetArch: "linux/amd64"}, Policy{Strategy: StrategyLeastLoaded, PlacementOrder: []string{"mac", "cloud"}}, "cloud"},
		{"default beats order", []NodeInfo{cloud, lin}, Query{}, Policy{DefaultNode: "cloud", PlacementOrder: []string{"lin"}}, "cloud"},
		{"unusable default falls to order", []NodeInfo{pnode("cloud", func(n *NodeInfo) { n.Draining = true }), lin}, Query{}, Policy{DefaultNode: "cloud", PlacementOrder: []string{"lin"}}, "lin"},
		{"unknown ids ignored", []NodeInfo{cloud, lin}, Query{}, Policy{Strategy: StrategyLeastLoaded, PlacementOrder: []string{"ghost", "lin"}, DefaultNode: "gone"}, "lin"},
		{"unlisted rank by scoring", []NodeInfo{pnode("a", func(n *NodeInfo) { n.SlotsUsed = 1 }), pnode("b", nil)}, Query{}, Policy{Strategy: StrategyLeastLoaded, PlacementOrder: []string{"ghost"}}, "b"},
		{"listed full, unlisted free", []NodeInfo{pnode("a", func(n *NodeInfo) { n.SlotsUsed = 2 }), pnode("b", nil)}, Query{}, Policy{Strategy: StrategyLeastLoaded, PlacementOrder: []string{"a"}}, "b"},
		{"tie keeps list order", []NodeInfo{cloud, lin}, Query{}, Policy{Strategy: StrategyLeastLoaded, PlacementOrder: []string{"lin", "cloud"}}, "lin"},
		{"label guard kept", []NodeInfo{cloud, pnode("lin", func(n *NodeInfo) { n.Labels = map[string]string{"gpu": ""} })}, Query{Labels: map[string]string{"gpu": ""}}, Policy{PlacementOrder: []string{"cloud", "lin"}}, "lin"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := ChooseBuildNode(tt.nodes, tt.q, tt.p); got.Node != tt.want {
				t.Fatalf("node = %q (%s), want %q", got.Node, got.Reason, tt.want)
			}
		})
	}
}

func TestControlPlanePolicies(t *testing.T) {
	local := NodeInfo{Name: "control plane", Local: true, Online: true, AcceptsBuildWorkloads: true, SlotsTotal: 1}
	online := pnode("n1", nil)
	offline := pnode("n1", func(n *NodeInfo) { n.Online = false })

	t.Run("last_resort falls back with the old reason", func(t *testing.T) {
		d := ChooseBuildNode([]NodeInfo{local, offline}, Query{}, Policy{ControlPlane: ControlPlaneLastResort})
		if d.Node != "" || d.Kind != FallbackNoNodeOnline || d.Reason != "control plane: no build node is online and accepting work" {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("never blocks and keeps the arch", func(t *testing.T) {
		d := ChooseBuildNode([]NodeInfo{local, offline}, Query{TargetArch: "linux/arm64"}, Policy{ControlPlane: ControlPlaneNever})
		if d.Node != "" || d.Kind != FallbackControlPlaneBlocked || d.Arch != "linux/arm64" {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("never blocks a per app control plane choice", func(t *testing.T) {
		d := ChooseBuildNode([]NodeInfo{local, online}, Query{Mode: ModeControlPlane}, Policy{ControlPlane: ControlPlaneNever})
		if d.Kind != FallbackControlPlaneBlocked {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("never still uses an online node", func(t *testing.T) {
		if d := ChooseBuildNode([]NodeInfo{local, online}, Query{}, Policy{ControlPlane: ControlPlaneNever}); d.Node != "n1" {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("allow ranks the control plane by order", func(t *testing.T) {
		p := Policy{ControlPlane: ControlPlaneAllow, PlacementOrder: []string{PlacementControlPlane, "n1"}}
		d := ChooseBuildNode([]NodeInfo{local, online}, Query{}, p)
		if d.Node != "" || d.Kind != FallbackPlacementOrder || d.Kind.wantsRunner() {
			t.Fatalf("got %+v", d)
		}
		p.PlacementOrder = []string{"n1", PlacementControlPlane}
		if d := ChooseBuildNode([]NodeInfo{local, online}, Query{}, p); d.Node != "n1" {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("allow full control plane yields to the node", func(t *testing.T) {
		busy := local
		busy.SlotsUsed = 1
		p := Policy{ControlPlane: ControlPlaneAllow, PlacementOrder: []string{PlacementControlPlane, "n1"}}
		if d := ChooseBuildNode([]NodeInfo{busy, online}, Query{}, p); d.Node != "n1" {
			t.Fatalf("got %+v", d)
		}
	})
	t.Run("order entry ignored under last_resort", func(t *testing.T) {
		p := Policy{ControlPlane: ControlPlaneLastResort, PlacementOrder: []string{PlacementControlPlane, "n1"}}
		if d := ChooseBuildNode([]NodeInfo{local, online}, Query{}, p); d.Node != "n1" {
			t.Fatalf("got %+v", d)
		}
	})
}

func TestNeverBlocksRouterAndCountsAsDemand(t *testing.T) {
	offline := onlineNode()
	offline.Online = false
	r := demandRouter([]NodeInfo{offline}, Query{TargetArch: "linux/arm64"})
	r.policy = func(context.Context) Policy {
		return Policy{Strategy: StrategyLeastLoaded, ControlPlane: ControlPlaneNever}
	}
	var got []Demand
	r.SetDemandHook(func(d Demand) { got = append(got, d) })
	node, err := r.selectNode(t.Context(), "web")
	if node != "" || !errors.Is(err, ErrControlPlaneBuildBlocked) {
		t.Fatalf("selectNode = %q, %v", node, err)
	}
	if len(got) != 1 || got[0].Kind != FallbackControlPlaneBlocked || got[0].Arch != "linux/arm64" {
		t.Fatalf("demands = %+v", got)
	}
}

func TestMacNodeBuildsLinuxImages(t *testing.T) {
	mac := pnode("mac", func(n *NodeInfo) { n.Arch = "darwin/arm64" })
	lin := pnode("lin", func(n *NodeInfo) { n.Arch = "linux/arm64" })
	q := Query{TargetArch: "linux/arm64"}
	for _, strat := range []Strategy{StrategyFirst, StrategyLeastLoaded} {
		p := Policy{Strategy: strat, PlacementOrder: []string{"mac", "lin"}}
		if d := ChooseBuildNode([]NodeInfo{lin, mac}, q, p); d.Node != "mac" {
			t.Fatalf("%s: want the mac node from the order, got %+v", strat, d)
		}
	}
	if d := ChooseBuildNode([]NodeInfo{mac}, Query{TargetArch: "linux/amd64"}, Policy{Strategy: StrategyLeastLoaded}); d.Node != "" {
		t.Fatalf("an arm64 Mac must not take an amd64 build: %+v", d)
	}
	if got := ContainerPlatform("darwin/arm64"); got != "linux/arm64" {
		t.Fatalf("container platform %q", got)
	}
}
