package api

import (
	"context"

	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// planPerNode picks one node per eligible node for a workload: per-node service.
// It needs no spread setting: the workload kind is the opt in. An empty plan
// with a Refusal tells the reconciler to keep the committed placement.
func (rt *Router) planPerNode(ctx context.Context, svc store.DesiredService) ReplicaSpreadPlan {
	if why := remoteGrantRefusal(svc, "another node"); why != "" {
		return ReplicaSpreadPlan{Refusal: why}
	}
	cands, err := rt.placementCandidates(ctx)
	if err != nil {
		return ReplicaSpreadPlan{Refusal: "could not read the node list: " + err.Error()}
	}
	sel, err := rt.selectorFor(ctx, store.NodeMoveKindApp, svc.Name)
	if err != nil {
		return ReplicaSpreadPlan{Refusal: "could not read the node selector: " + err.Error()}
	}
	req := placement.Request{Selector: sel, Needs: serviceRequests(svc.Resources, 1), Policy: rt.currentPlacementPolicy(ctx)}
	cands, req, err = rt.ruledRequest(ctx, store.NodeMoveKindApp, svc.Name, cands, req)
	if err != nil {
		return ReplicaSpreadPlan{Refusal: "could not read the placement rules: " + err.Error()}
	}
	cands, _ = rt.dropWithoutFence(ctx, cands)
	held := svc.ReplicaNodes
	if len(held) == 0 {
		held = []string{svc.NodeID}
	}
	current := make([]string, len(held))
	for i, n := range held {
		current[i] = rt.placementID(n)
	}
	ids := placement.PlanPerNode(cands, req, current, svc.PerNodeDrain)
	if len(ids) == 0 {
		return ReplicaSpreadPlan{Refusal: "no node is eligible for a per-node service"}
	}
	nodes := make([]string, len(ids))
	for i, id := range ids {
		if id == rt.localNodeID {
			id = ""
		}
		nodes[i] = id
	}
	return ReplicaSpreadPlan{Nodes: nodes}
}

// isPerNode reports whether svc asked for one replica on every eligible node.
func isPerNode(svc store.DesiredService) bool { return svc.Workload == spec.WorkloadPerNode }
