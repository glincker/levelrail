package api

import (
	"net/http"

	"github.com/glincker/levelrail/internal/store"
)

// registerMultiNodeRoutes wires node moves, drains, labels, selectors and
// mesh pair diagnostics.
func (rt *Router) registerMultiNodeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/apps/{name}/move", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleStartMove(store.NodeMoveKindApp)))
	// Dry run of the move: method, downtime, data size and any refusal, changing nothing.
	mux.HandleFunc("GET /api/v1/apps/{name}/move/preview", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handlePreviewMove(store.NodeMoveKindApp)))
	mux.HandleFunc("POST /api/v1/databases/{name}/move", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleStartMove(store.NodeMoveKindDatabase)))
	// Dry run of the move: method, downtime, data size and any refusal, changing nothing.
	mux.HandleFunc("GET /api/v1/databases/{name}/move/preview", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handlePreviewMove(store.NodeMoveKindDatabase)))
	// Dry run of moving every database and app of a project to one node, changing nothing.
	mux.HandleFunc("GET /api/v1/projects/{id}/move/preview", rt.requireAbility(AbilityRoot, rt.requireProjectAccess(AbilityRoot, rt.handlePreviewProjectMove)))
	// Starts the next move of a project, databases first, and nothing when any item is refused.
	mux.HandleFunc("POST /api/v1/projects/{id}/move", rt.requireAbility(AbilityRoot, rt.requireProjectAccess(AbilityRoot, rt.handleStartProjectMove)))
	mux.HandleFunc("GET /api/v1/apps/{name}/placement", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPlacement(store.NodeMoveKindApp)))
	mux.HandleFunc("GET /api/v1/apps/{name}/placement/decision", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetPlacementDecision(store.NodeMoveKindApp)))
	mux.HandleFunc("GET /api/v1/databases/{name}/placement/decision", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetPlacementDecision(store.NodeMoveKindDatabase)))
	mux.HandleFunc("GET /api/v1/nodes/allocations", rt.requireAbility(AbilityRoot, rt.handleNodeAllocations))
	mux.HandleFunc("GET /api/v1/nodes/domains", rt.requireAbility(AbilityRoot, rt.handleNodeDomains))
	// Hardware, system and address facts of every node, ?format=csv for a file.
	mux.HandleFunc("GET /api/v1/nodes/inventory", rt.requireAbility(AbilityRoot, rt.handleNodeInventory))
	// Addresses and published ports in use across the fleet, ?format=csv for a file.
	mux.HandleFunc("GET /api/v1/network-register", rt.requireAbility(AbilityRoot, rt.handleNetworkRegister))
	// Purchase, warranty and owner facts of servers and devices, ?format=csv for a file.
	mux.HandleFunc("GET /api/v1/asset-records", rt.requireAbility(AbilityRoot, rt.handleListAssetRecords))
	mux.HandleFunc("PUT /api/v1/asset-records/{kind}/{id}", rt.requireAbility(AbilityRoot, rt.handleSaveAssetRecord))
	mux.HandleFunc("POST /api/v1/asset-records/import", rt.requireAbility(AbilityRoot, rt.handleImportAssetRecords))
	mux.HandleFunc("GET /api/v1/nodes/{id}/onboarding", rt.requireAbility(AbilityRoot, rt.handleGetNodeOnboarding))
	mux.HandleFunc("GET /api/v1/nodes/zones", rt.requireAbility(AbilityRoot, rt.handleListZones))
	mux.HandleFunc("GET /api/v1/nodes/placement-simulation", rt.requireAbility(AbilityRoot, rt.handlePlacementSimulation))
	mux.HandleFunc("GET /api/v1/nodes/failure-simulation", rt.requireAbility(AbilityRoot, rt.handleFailureSimulation))
	mux.HandleFunc("PUT /api/v1/apps/{name}/placement", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetPlacement(store.NodeMoveKindApp)))
	mux.HandleFunc("GET /api/v1/databases/{name}/placement", rt.requireAbilityForResource(AbilityRead, databaseResourceFromPath, rt.handleGetPlacement(store.NodeMoveKindDatabase)))
	mux.HandleFunc("PUT /api/v1/databases/{name}/placement", rt.requireAbilityForResource(AbilityRoot, databaseResourceFromPath, rt.handleSetPlacement(store.NodeMoveKindDatabase)))
	mux.HandleFunc("GET /api/v1/node-moves", rt.requireAbility(AbilityRoot, rt.handleListNodeMoves))
	mux.HandleFunc("GET /api/v1/node-moves/{id}", rt.requireAbility(AbilityRoot, rt.handleGetNodeMove))
	// Cancels a running move before the new copy takes over; the source starts again. 409 once it is too late.
	mux.HandleFunc("POST /api/v1/node-moves/{id}/cancel", rt.requireAbility(AbilityRoot, rt.handleCancelNodeMove))
	mux.HandleFunc("GET /api/v1/node-drains/{id}", rt.requireAbility(AbilityRoot, rt.handleGetNodeDrain))
	mux.HandleFunc("GET /api/v1/nodes/{id}/drains", rt.requireAbility(AbilityRoot, rt.handleListNodeDrains))
	mux.HandleFunc("GET /api/v1/node-pools", rt.requireAbility(AbilityRoot, rt.handleListNodePools))
	mux.HandleFunc("PUT /api/v1/node-pools/{name}", rt.requireAbility(AbilityRoot, rt.handleSetNodePool))
	mux.HandleFunc("DELETE /api/v1/node-pools/{name}", rt.requireAbility(AbilityRoot, rt.handleDeleteNodePool))
	mux.HandleFunc("PUT /api/v1/apps/{name}/pool", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetAppPool))
	mux.HandleFunc("GET /api/v1/apps/{name}/warm", rt.requireAbilityForResource(AbilityRead, appResourceFromPath, rt.handleGetAppWarm))
	mux.HandleFunc("PUT /api/v1/apps/{name}/warm", rt.requireAbilityForResource(AbilityRoot, appResourceFromPath, rt.handleSetAppWarm))
	mux.HandleFunc("GET /api/v1/nodes/{id}/labels", rt.requireAbility(AbilityRoot, rt.handleGetNodeLabels))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/labels", rt.requireAbility(AbilityRoot, rt.handleSetNodeLabels))
	mux.HandleFunc("GET /api/v1/nodes/{id}/taints", rt.requireAbility(AbilityRoot, rt.handleGetNodeTaints))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/taints", rt.requireAbility(AbilityRoot, rt.handleSetNodeTaints))
	mux.HandleFunc("GET /api/v1/nodes/{id}/reservations", rt.requireAbility(AbilityRoot, rt.handleListNodeReservations))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/reservations/{purpose}", rt.requireAbility(AbilityRoot, rt.handleSetNodeReservation))
	mux.HandleFunc("DELETE /api/v1/nodes/{id}/reservations/{purpose}", rt.requireAbility(AbilityRoot, rt.handleClearNodeReservation))
	mux.HandleFunc("GET /api/v1/nodes/{id}/failure", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleGetNodeFailure))
	mux.HandleFunc("PUT /api/v1/nodes/{id}/failure-policy", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleSetNodeFailurePolicy))
	mux.HandleFunc("GET /api/v1/nodes/{id}/failure/timeline", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleNodeFailureTimeline))
	mux.HandleFunc("POST /api/v1/nodes/{id}/failure/lost", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleMarkNodeLost))
	mux.HandleFunc("POST /api/v1/nodes/{id}/failure/resolve", rt.requireAbilityForResource(AbilityRoot, nodeResourceFromPath, rt.handleResolveNodeFailure))
	mux.HandleFunc("GET /api/v1/mesh/connectivity", rt.requireAbility(AbilityRoot, rt.handleMeshConnectivity))
}
