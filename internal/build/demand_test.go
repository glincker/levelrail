package build

import (
	"context"
	"log/slog"
	"testing"
)

type nopRemote struct{ NodeBuilder }

func demandRouter(nodes []NodeInfo, q Query) *Router {
	return &Router{
		nodes:  func(context.Context) ([]NodeInfo, error) { return nodes, nil },
		remote: nopRemote{},
		logger: slog.Default(),
		policy: func(context.Context) Policy { return Policy{Strategy: StrategyLeastLoaded} },
		query:  func(context.Context, string) Query { return q },
	}
}

func onlineNode() NodeInfo {
	return NodeInfo{ID: "n1", Name: "n1", AcceptsBuildWorkloads: true, Online: true, Arch: "linux/amd64"}
}

func TestDemandHookFiresPerFallbackKind(t *testing.T) {
	offline := onlineNode()
	offline.Online = false
	tests := []struct {
		name  string
		nodes []NodeInfo
		q     Query
		want  FallbackKind
		arch  string
	}{
		{"no nodes", nil, Query{TargetArch: "linux/arm64"}, FallbackNoBuildNodes, "linux/arm64"},
		{"none online", []NodeInfo{offline}, Query{}, FallbackNoNodeOnline, ""},
		{"platform missing", []NodeInfo{onlineNode()}, Query{TargetArch: "linux/arm64"}, FallbackPlatformMissing, "linux/arm64"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := demandRouter(tt.nodes, tt.q)
			var got []Demand
			r.SetDemandHook(func(d Demand) { got = append(got, d) })
			node, err := r.selectNode(t.Context(), "web")
			if err != nil || node != "" {
				t.Fatalf("selectNode = %q, %v; want control plane", node, err)
			}
			if len(got) != 1 || got[0].Kind != tt.want || got[0].Arch != tt.arch || got[0].App != "web" || got[0].At.IsZero() {
				t.Fatalf("demands = %+v, want one %s", got, tt.want)
			}
		})
	}
}

func TestDemandHookSilentWhenNotWanted(t *testing.T) {
	calls := 0
	hook := func(Demand) { calls++ }

	r := demandRouter([]NodeInfo{onlineNode()}, Query{})
	r.SetDemandHook(hook)
	if node, _ := r.selectNode(t.Context(), "web"); node != "n1" {
		t.Fatalf("node = %q, want n1", node)
	}
	r = demandRouter(nil, Query{Mode: ModeControlPlane})
	r.SetDemandHook(hook)
	_, _ = r.selectNode(t.Context(), "web")
	r = demandRouter([]NodeInfo{onlineNode()}, Query{Labels: map[string]string{"gpu": ""}})
	r.SetDemandHook(hook)
	_, _ = r.selectNode(t.Context(), "web")
	if calls != 0 {
		t.Fatalf("hook called %d times, want 0", calls)
	}
}

func TestDemandHookHonorsLimiterDecision(t *testing.T) {
	r := demandRouter(nil, Query{})
	calls := 0
	r.SetDemandHook(func(Demand) { calls++ })
	ctx := WithDecision(t.Context(), Decision{Kind: FallbackNoNodeOnline})
	_, _ = r.selectNode(ctx, "web")
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestDemandHookNilAndPanicSafe(t *testing.T) {
	r := demandRouter(nil, Query{})
	if node, err := r.selectNode(t.Context(), "web"); node != "" || err != nil {
		t.Fatalf("nil hook: %q, %v", node, err)
	}
	r.SetDemandHook(func(Demand) { panic("boom") })
	if node, err := r.selectNode(t.Context(), "web"); node != "" || err != nil {
		t.Fatalf("panicking hook changed the result: %q, %v", node, err)
	}
	r.SetDemandHook(nil)
	_, _ = r.selectNode(t.Context(), "web")
}

func TestDemandHookCannotChangeDecision(t *testing.T) {
	r := demandRouter(nil, Query{TargetArch: "linux/arm64"})
	before := r.Decide(t.Context(), "web")
	r.SetDemandHook(func(Demand) {})
	_, _ = r.selectNode(t.Context(), "web")
	if after := r.Decide(t.Context(), "web"); after != before {
		t.Fatalf("decision changed: %+v vs %+v", after, before)
	}
}
