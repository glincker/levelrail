package api

import (
	"context"
	"net/http"

	"github.com/glincker/levelrail/internal/providerpool"
	"github.com/glincker/levelrail/internal/provision"
	"github.com/glincker/levelrail/internal/store"
)

// powerNeedsConfirm is true for the actions that take a machine's workloads offline.
func powerNeedsConfirm(k provision.InstanceActionKind) bool {
	// ref: e898077cdae7
	switch k {
	case provision.InstanceActionStop, provision.InstanceActionSoftStop, provision.InstanceActionReboot, provision.InstanceActionSoftReboot:
		return true
	}
	return false
}

// machineBackingNodes names the nodes a machine backs: its link first, then a
// cached address match. Several names mean the match is ambiguous. known is false
// when the answer could not be established, so callers must not treat it as "none".
func (rt *Router) machineBackingNodes(ctx context.Context, accountID, machineID string) (nodes []providerpool.NodeRef, known bool) {
	ls, ok := rt.apps.(providerPoolStore)
	if !ok || rt.nodes == nil {
		return nil, false
	}
	links, err := ls.ListNodeProviderLinks(ctx, accountID)
	if err != nil {
		return nil, false
	}
	for _, l := range links {
		if l.MachineID != machineID {
			continue
		}
		name := l.NodeID
		if n, nerr := rt.nodes.GetNode(ctx, l.NodeID); nerr == nil && n != nil {
			name = n.Name
		}
		return []providerpool.NodeRef{{ID: l.NodeID, Name: name}}, true
	}
	inv := rt.providerPool()
	if inv == nil {
		return nil, false
	}
	m, err := inv.Get(ctx, accountID, machineID, false)
	if err != nil {
		return nil, false
	}
	if m.Node != nil {
		return []providerpool.NodeRef{*m.Node}, true
	}
	return m.Candidates, true
}

// powerGate enforces the extra rules for taking a node's machine offline: no agent
// tokens, and the caller must type the node name. It writes the refusal itself.
func (rt *Router) powerGate(w http.ResponseWriter, r *http.Request, a store.CloudAccount, machineID string, kind provision.InstanceActionKind, confirm string) bool {
	if !powerNeedsConfirm(kind) {
		return true
	}
	nodes, known := rt.machineBackingNodes(r.Context(), a.ID, machineID)
	if !known {
		writeError(w, http.StatusConflict, "could not tell whether this machine backs a node, so it will not be stopped or restarted, try again")
		return false
	}
	if len(nodes) == 0 {
		return true
	}
	// No approval flow exists for cloud power actions, so agents fail closed.
	if rt.callerIsAgent(r) {
		writeError(w, http.StatusForbidden, "agents cannot stop or restart a machine that backs a node, a person must")
		return false
	}
	if _, pinned := rt.currentPinnedSession(r); pinned {
		writeError(w, http.StatusForbidden, "agents cannot stop or restart a machine that backs a node, a person must")
		return false
	}
	if len(nodes) > 1 {
		writeError(w, http.StatusConflict, "the machine matches several nodes, link it to one node first")
		return false
	}
	if confirm != nodes[0].Name {
		writeError(w, http.StatusBadRequest, "this machine backs the node "+nodes[0].Name+", send confirm set to that node name")
		return false
	}
	return true
}
