package build

import (
	"reflect"
	"strings"
	"testing"
)

func TestPlacementDriverKeepsDecisionsWhenUnrequestedOrBuildkit(t *testing.T) {
	nodes := []NodeInfo{pnode("b", nil), pnode("a", func(n *NodeInfo) { n.SlotsUsed = 1 }), pnode("c", func(n *NodeInfo) { n.Online = false })}
	local := NodeInfo{Name: "control plane", Local: true, Online: true, AcceptsBuildWorkloads: true}
	nodeSets := [][]NodeInfo{nodes, append([]NodeInfo{local}, nodes...), nil, {local}}
	queries := []Query{{}, {TargetArch: "linux/arm64"}, {Preferred: "b"}, {Pinned: "a"}, {Pinned: "c"}, {Mode: ModeControlPlane}, {Labels: map[string]string{"gpu": ""}}, {LastNode: "a"}}
	for _, strat := range []Strategy{StrategyFirst, StrategyLeastLoaded, StrategySticky} {
		for _, set := range nodeSets {
			for _, q := range queries {
				p := Policy{Strategy: strat}
				want := ChooseBuildNode(set, q, p)
				for _, driver := range []string{"", DriverBuildKit} {
					q2 := q
					q2.Driver = driver
					if got := ChooseBuildNode(set, q2, p); !reflect.DeepEqual(got, want) {
						t.Fatalf("%s driver %q %+v: got %+v, want %+v", strat, driver, q, got, want)
					}
				}
			}
		}
	}
}

func TestPlacementSkipsNodesWithoutTheDriver(t *testing.T) {
	old := pnode("a", nil)
	both := pnode("b", func(n *NodeInfo) { n.Drivers = []string{"buildkit", "buildah"} })
	bah := pnode("c", func(n *NodeInfo) { n.Drivers = []string{"buildah"} })
	for _, strat := range []Strategy{StrategyFirst, StrategyLeastLoaded} {
		p := Policy{Strategy: strat}
		if d := ChooseBuildNode([]NodeInfo{old, both, bah}, Query{Driver: "buildah"}, p); d.Node != "b" {
			t.Fatalf("%s: node %q (%s), want b", strat, d.Node, d.Reason)
		}
		if d := ChooseBuildNode([]NodeInfo{old, bah}, Query{Driver: DriverBuildKit}, p); d.Node != "a" {
			t.Fatalf("%s: buildkit build went to %q", strat, d.Node)
		}
		d := ChooseBuildNode([]NodeInfo{old}, Query{Driver: "buildah"}, p)
		if d.Node != "" || d.Kind != FallbackDriverMissing || !strings.Contains(d.Reason, "buildah") {
			t.Fatalf("%s: got %+v", strat, d)
		}
	}
	d := ChooseBuildNode([]NodeInfo{old}, Query{Driver: "buildah", Pinned: "a"}, Policy{})
	if d.Node != "" || !strings.Contains(d.Reason, SkipReasonDriverMissing) {
		t.Fatalf("pinned got %+v", d)
	}
}
