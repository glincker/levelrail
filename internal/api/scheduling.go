package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/glincker/levelrail/internal/core"
	"github.com/glincker/levelrail/internal/placement"
)

// createPlacement carries one create request's placement through
// resolveCreateNodePlacement and back to the handler that records it.
type createPlacement struct {
	Kind     string
	Name     string
	Needs    placement.Resources
	Rules    placementRules
	decision *placement.Decision
}

// autoPlaceNode picks a node for a new app or database whose create request
// omitted node_id: the eligible node with the most headroom, spread by
// load on a tie. It returns "" (local) when auto-placement is off or no
// node is registered or usable, and an error when nodes exist but none has
// room, so a full cluster fails the create instead of overloading a node.
// preferLocalIngress favors the control plane's own node when it fits,
// since ingress has no mesh path to a worker node yet (CrossNodeIngress).
func (rt *Router) autoPlaceNode(ctx context.Context, preferLocalIngress bool, needs placement.Resources, rules placementRules) (string, *placement.Decision, error) {
	if !rt.autoPlacementEnabled {
		return "", nil, nil
	}
	inv, err := rt.loadPlacementInventory(ctx)
	if err != nil {
		return "", nil, err
	}
	if len(inv.nodes) == 0 {
		return "", nil, nil
	}
	cands, err := rt.candidatesFrom(ctx, inv)
	if err != nil {
		return "", nil, err
	}
	cands = rt.reachableCandidates(ctx, cands)
	req := rules.request(placement.Request{Needs: needs, Policy: rt.currentPlacementPolicy(ctx)})
	if cands, err = rt.withWorkloads(ctx, rules, "", cands); err != nil {
		return "", nil, err
	}
	if preferLocalIngress {
		req.Prefer = rt.localNodeID
	}
	d, err := core.Spread(ctx, cands, req)
	switch {
	case err == nil:
		return d.NodeID, &d, nil
	case errors.Is(err, core.ErrPaused):
		return "", nil, err
	case d.CapacityBlocked():
		if hd, ok := rt.controlHostCreateFallback(ctx, req, rules); ok {
			return "", &hd, nil
		}
		return "", &d, err
	}
	return "", nil, nil
}

// reachableCandidates drops nodes this control plane cannot send traffic to.
func (rt *Router) reachableCandidates(ctx context.Context, cands []placement.Candidate) []placement.Candidate {
	if rt.meshPaths == nil {
		return cands
	}
	out := make([]placement.Candidate, 0, len(cands))
	for _, c := range cands {
		if rt.isLocalNode(c.ID) || rt.viaAgentTunnel(c.ID) {
			out = append(out, c)
			continue
		}
		if path, err := rt.meshPaths.Path(ctx, c.ID); err == nil && (path.Local || path.Usable) {
			out = append(out, c)
		}
	}
	return out
}

// controlHostCreateFallback places a create no registered node has room for on the control plane host.
func (rt *Router) controlHostCreateFallback(ctx context.Context, req placement.Request, rules placementRules) (placement.Decision, bool) {
	if rt.localNodeID != "" {
		return placement.Decision{}, false
	}
	cands, err := rt.controlHostCandidates(ctx)
	if err != nil {
		return placement.Decision{}, false
	}
	if cands, err = rt.withWorkloads(ctx, rules, "", cands); err != nil {
		return placement.Decision{}, false
	}
	d, err := core.Spread(ctx, cands, req)
	d.NodeID = ""
	return d, err == nil
}

// nodeIDKeyPresent reports whether body's top-level JSON object includes
// a "node_id" key at all (any value, including null or ""), the
// distinction handleCreateApp/handleCreateDatabase need between an
// explicit placement override and a genuinely omitted field: appResource/
// databaseResource's own NodeID field is a plain string, which on its
// own can't tell "the caller sent an empty string" apart from "the
// caller sent nothing." A malformed body reports false, matching the
// caller's own primary json.Unmarshal, which will have already rejected
// it by the time this is consulted.
func nodeIDKeyPresent(body []byte) bool {
	var probe map[string]json.RawMessage
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	_, ok := probe["node_id"]
	return ok
}

// resolveCreateNodePlacement is handleCreateApp/handleCreateDatabase's
// shared node_id resolution: an explicit node_id in the body (even "")
// is validated as a placement override and left untouched in *nodeID/
// *autoPlaced; node_id omitted entirely lets autoPlaceNode pick one by
// headroom, writing its result into both. When nothing fits it answers 409
// with the shortfall per node. cp.decision is set for the caller to
// record once the create is saved. ok is false once the full HTTP response
// has been written; the caller should return immediately.
func (rt *Router) resolveCreateNodePlacement(w http.ResponseWriter, r *http.Request, body []byte, nodeID *string, autoPlaced *bool, hasDomains bool, cp *createPlacement, logContext string) (ok bool) {
	if nodeIDKeyPresent(body) {
		if err := rt.authorizePlacementTarget(r, *nodeID); err != nil {
			rt.respondPlacementValidationError(w, err, *nodeID, logContext+": validate node failed")
			return false
		}
		if *nodeID != "" {
			if cands, err := rt.placementCandidates(r.Context()); err == nil {
				if withW, werr := rt.withWorkloads(r.Context(), cp.Rules, "", cands); werr == nil {
					cands = withW
				}
				d := placement.Pinned(cands, cp.Rules.request(placement.Request{Needs: cp.Needs, Policy: rt.currentPlacementPolicy(r.Context())}), *nodeID)
				cp.decision = &d
			}
		}
		return true
	}

	placed, d, err := rt.autoPlaceNode(r.Context(), hasDomains, cp.Needs, cp.Rules)
	if errors.Is(err, placement.ErrNoEligibleNode) {
		writeError(w, http.StatusConflict, strings.TrimPrefix(err.Error(), "placement: ")+". Free capacity, add a node, or pass node_id to place it on a node anyway.")
		return false
	}
	if err != nil {
		rt.internalError(w, logContext+": auto-place node failed", err)
		return false
	}
	*nodeID = placed
	*autoPlaced = placed != ""
	cp.decision = d
	return true
}

// recordCreatePlacement stores the decision once the resource exists, and
// only when the node it was made for is the node the resource ended on.
func (rt *Router) recordCreatePlacement(ctx context.Context, cp *createPlacement, finalNodeID string) {
	if cp.decision == nil || cp.decision.NodeID != finalNodeID {
		return
	}
	rt.recordPlacement(ctx, cp.Kind, cp.Name, placementTriggerCreate, *cp.decision)
}
