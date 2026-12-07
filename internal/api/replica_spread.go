package api

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/bindaddr"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

// KeyPlacementReplicaSpread turns on spreading one app's replicas over nodes.
const KeyPlacementReplicaSpread = "placement.replica_spread"

// Keys for the persisted cleanup list of nodes a spread app may still run on.
const (
	KeyPlacementReplicaSpreadCleanupRetry  = "placement.replica_spread_cleanup_retry"
	KeyPlacementReplicaSpreadCleanupMaxAge = "placement.replica_spread_cleanup_max_age"
)

const (
	spreadCleanupRetryDefault  = 30 * time.Second
	spreadCleanupRetryFloor    = time.Second
	spreadCleanupRetryCeiling  = time.Hour
	spreadCleanupMaxAgeDefault = 168 * time.Hour
	spreadCleanupMaxAgeFloor   = time.Hour
	spreadCleanupMaxAgeCeiling = 90 * 24 * time.Hour
)

func spreadDurationCheck(floor, ceiling time.Duration) func(string) error {
	return func(canonical string) error {
		if d, err := time.ParseDuration(canonical); err != nil || d < floor || d > ceiling {
			return fmt.Errorf("value must be between %s and %s", floor, ceiling)
		}
		return nil
	}
}

func init() {
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyPlacementReplicaSpread, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindBool,
		Default: "false", Env: "APP_PLACEMENT_REPLICA_SPREAD", Apply: runtimesettings.ApplyLive,
		Title:       "Spread replicas over nodes",
		Description: "Place each replica of a stateless app with more than one replica on a different eligible node, honoring taints, affinity and platform. Apps with volumes, local-only grants or a loopback bind address stay on one node. Experimental, off by default, stateless apps only; a cross-node cutover gate holds blue-green and rolling rollouts until every node is ready (unit tested, experimental); read on every reconcile pass. The cleanup list for a lost node is stored, so it survives a control plane restart and the node is cleaned when it returns. Deleting an app while one of its nodes is down leaves a replica on that node to remove by hand.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyPlacementReplicaSpreadCleanupRetry, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindDuration,
		Default: spreadCleanupRetryDefault.String(), Env: "APP_PLACEMENT_REPLICA_SPREAD_CLEANUP_RETRY", Apply: runtimesettings.ApplyLive,
		CheckValue:  spreadDurationCheck(spreadCleanupRetryFloor, spreadCleanupRetryCeiling),
		Title:       "Spread cleanup retry",
		Description: "Shortest wait after a failed cleanup of a node holding a spread replica before it is retried, so a down node is not dialed on every pass. Between 1s and 1h.",
	})
	runtimesettings.Register(runtimesettings.Definition{
		Key: KeyPlacementReplicaSpreadCleanupMaxAge, Category: runtimesettings.CategoryDeploys, Kind: runtimesettings.KindDuration,
		Default: spreadCleanupMaxAgeDefault.String(), Env: "APP_PLACEMENT_REPLICA_SPREAD_CLEANUP_MAX_AGE", Apply: runtimesettings.ApplyLive,
		CheckValue:  spreadDurationCheck(spreadCleanupMaxAgeFloor, spreadCleanupMaxAgeCeiling),
		Title:       "Spread cleanup max age",
		Description: "Age after which a cleanup row for a node that never returned is dropped and a warning is logged (no event is raised yet), a replica may still run there. Rows of nodes the app still places replicas on are kept, a deploy renews the age, and removing a node clears its rows. Between 1h and 2160h.",
	})
}

// ReplicaSpreadPlan is the outcome of planning one app's replicas.
// Nodes is nil when the app stays on one node; Refusal then says why, or is
// empty when spreading is simply off or not needed.
type ReplicaSpreadPlan struct {
	Nodes   []string
	Refusal string
}

// PlanReplicaSpread picks the node of every replica of svc. Node ids use the
// service convention, so the control plane node is "".
func (rt *Router) PlanReplicaSpread(ctx context.Context, svc store.DesiredService) ReplicaSpreadPlan {
	if isPerNode(svc) {
		return rt.planPerNode(ctx, svc)
	}
	if rt.runtimeSettings == nil || !rt.runtimeSettings.Bool(ctx, KeyPlacementReplicaSpread) || svc.Replicas <= 1 {
		return ReplicaSpreadPlan{}
	}
	if why := spreadRefusal(svc); why != "" {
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
	req := placement.Request{
		Selector: sel,
		Needs:    serviceRequests(svc.Resources, 1),
		Policy:   rt.currentPlacementPolicy(ctx),
	}
	cands, req, err = rt.ruledRequest(ctx, store.NodeMoveKindApp, svc.Name, cands, req)
	if err != nil {
		return ReplicaSpreadPlan{Refusal: "could not read the placement rules: " + err.Error()}
	}
	cands, noFence := rt.dropWithoutFence(ctx, cands)
	current := make([]string, svc.Replicas)
	for i := range current {
		switch {
		case i < len(svc.ReplicaNodes):
			current[i] = rt.placementID(svc.ReplicaNodes[i])
		case i == 0:
			current[i] = rt.placementID(svc.NodeID)
		}
	}
	plan, err := placement.PlanReplicas(cands, req, svc.Replicas, current)
	if err != nil {
		if errors.Is(err, placement.ErrNoEligibleNode) {
			return ReplicaSpreadPlan{Refusal: fmt.Sprintf("no node can take a replica: %v", err) + fenceNote(noFence)}
		}
		return ReplicaSpreadPlan{Refusal: err.Error()}
	}
	nodes := make([]string, len(plan))
	for i, id := range plan {
		if id == rt.localNodeID {
			id = ""
		}
		nodes[i] = id
	}
	if placement.SpreadsNodes(nodes) < 2 {
		return ReplicaSpreadPlan{Refusal: "only one node is eligible, so the replicas cannot spread" + fenceNote(noFence)}
	}
	return ReplicaSpreadPlan{Nodes: nodes}
}

// placementID maps the service convention ("" is the control plane node) to a candidate id.
func (rt *Router) placementID(nodeID string) string {
	if nodeID == "" {
		return rt.localNodeID
	}
	return nodeID
}

// spreadRefusal names why svc must stay on one node, or returns "".
func spreadRefusal(svc store.DesiredService) string {
	if why := placement.SpreadBlock(len(svc.Volumes), len(svc.BindMounts)); why != "" {
		return why
	}
	if msg := remoteGrantRefusal(svc, "another node"); msg != "" {
		return msg
	}
	// A replica bound to loopback on another node cannot be dialed, so it would get no traffic.
	ip, err := bindaddr.Resolve(svc.BindAddress)
	if err != nil || net.ParseIP(ip).IsLoopback() {
		return "the app binds to a loopback address, so replicas on other nodes would get no traffic. Set bind_address to public or a mesh address"
	}
	return ""
}

// dropWithoutFence removes remote nodes whose agent lacks fence token support while agent.fence_required is on.
func (rt *Router) dropWithoutFence(ctx context.Context, cands []placement.Candidate) ([]placement.Candidate, []string) {
	if !rt.runtimeSettings.Bool(ctx, runtimesettings.KeyAgentFenceRequired) {
		return cands, nil
	}
	caps, _ := rt.nodeCerts.sessions.(interface{ NodeCapabilities(string) []string })
	kept := make([]placement.Candidate, 0, len(cands))
	var dropped []string
	for _, c := range cands {
		if c.ID == rt.localNodeID || (caps != nil && slices.Contains(caps.NodeCapabilities(c.ID), agent.CapFenceToken)) {
			kept = append(kept, c)
			continue
		}
		dropped = append(dropped, c.ID)
	}
	return kept, dropped
}

func fenceNote(dropped []string) string {
	if len(dropped) == 0 {
		return ""
	}
	return ". Skipped for lacking fence token support while agent.fence_required is on: " + strings.Join(dropped, ", ")
}
