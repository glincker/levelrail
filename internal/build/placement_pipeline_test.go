package build

import (
	"strings"
	"testing"
)

func pipeNode(id, trust string) NodeInfo {
	return NodeInfo{ID: id, Name: id, AcceptsBuildWorkloads: true, Online: true, Trust: trust, SlotsTotal: 2}
}

func TestPlacePipelineJobSkipsPersonalBuilders(t *testing.T) {
	t.Parallel()
	nodes := []NodeInfo{pipeNode("a-personal", TrustPersonal), pipeNode("b-server", TrustServer)}
	d := PlacePipelineJob(nodes, Query{}, Policy{Strategy: StrategyLeastLoaded})
	if d.Node != "b-server" {
		t.Fatalf("node = %q (%s), want b-server", d.Node, d.Reason)
	}
}

func TestPlacePipelineJobNeverPolicyBlocksWithoutNode(t *testing.T) {
	t.Parallel()
	d := PlacePipelineJob([]NodeInfo{pipeNode("a", TrustPersonal)}, Query{}, Policy{ControlPlane: ControlPlaneNever})
	if d.Kind != FallbackControlPlaneBlocked || !strings.Contains(d.Reason, "never build") {
		t.Fatalf("decision = %+v", d)
	}
}

func TestPlacePipelineJobOrderRespected(t *testing.T) {
	t.Parallel()
	nodes := []NodeInfo{pipeNode("a", TrustServer), pipeNode("b", TrustServer)}
	d := PlacePipelineJob(nodes, Query{}, Policy{PlacementOrder: []string{"b", "a"}})
	if d.Node != "b" {
		t.Fatalf("node = %q (%s), want b", d.Node, d.Reason)
	}
}

func TestWarmNodeOnlyBreaksTies(t *testing.T) {
	t.Parallel()
	p := Policy{Strategy: StrategyLeastLoaded}
	equal := []NodeInfo{pipeNode("a", TrustServer), pipeNode("b", TrustServer)}
	if d := PlacePipelineJob(equal, Query{WarmNodes: map[string]bool{"b": true}}, p); d.Node != "b" {
		t.Errorf("tie: node = %q, want warm b", d.Node)
	}
	busy := pipeNode("b", TrustServer)
	busy.SlotsUsed = 2
	if d := PlacePipelineJob([]NodeInfo{pipeNode("a", TrustServer), busy}, Query{WarmNodes: map[string]bool{"b": true}}, p); d.Node != "a" {
		t.Errorf("busy warm node won: %q", d.Node)
	}
}
