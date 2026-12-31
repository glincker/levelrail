package api

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/store"
)

// setAppNodeRequest is PUT /api/v1/apps/{name}/node's body.
type setAppNodeRequest struct {
	// NodeID is which node to place the app on; empty string moves it
	// back to this control plane's own local node, the same convention
	// store.DesiredService.NodeID's own doc comment establishes.
	NodeID string `json:"node_id"`
}

// handleSetAppNode handles PUT /api/v1/apps/{name}/node. A non-empty node_id
// is checked against the node registry so a typo fails with 400 instead of
// parking the service on a node that never reconciles it.
func (rt *Router) reloadAndWriteApp(w http.ResponseWriter, r *http.Request, name, logContext string) {
	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if err != nil {
		rt.internalError(w, "api: "+logContext+": reload after update failed", err, slog.String("name", name))
		return
	}
	rt.nudgeReconciler()
	writeJSON(w, http.StatusOK, rt.appOut(r.Context(), *svc))
}

func (rt *Router) handleSetAppNode(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setAppNodeRequest
	if !decodeReq(w, r, &req) {
		return
	}

	req.NodeID = rt.canonicalNodeID(req.NodeID)
	// Cordon means "unschedulable for new placements," and this is a new
	// placement even when the service already exists, since it's
	// actively choosing to move it here.
	if err := rt.authorizePlacementTarget(r, req.NodeID); err != nil {
		rt.respondPlacementValidationError(w, err, req.NodeID, "api: set app node: look up node failed")
		return
	}

	existing, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app node: load existing failed", err, slog.String("name", name))
		return
	}
	if msg, err := rt.gpuPlacementError(r.Context(), existing, req.NodeID, rt.portHolderVisible(r)); err != nil {
		rt.internalError(w, "api: set app node: gpu check failed", err, slog.String("name", name))
		return
	} else if msg != "" {
		writeError(w, http.StatusBadRequest, msg)
		return
	}
	if hold, err := rt.placementHold(r.Context(), *existing); err != nil {
		rt.internalError(w, "api: set app node: look for volume work failed", err, slog.String("name", name))
		return
	} else if hold != "" {
		writeError(w, http.StatusConflict, hold)
		return
	}
	if err := rt.applyPlainNodeMove(r.Context(), name, existing.NodeID, req.NodeID); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app node failed", err, slog.String("name", name))
		return
	}

	rt.reloadAndWriteApp(w, r, name, "set app node")
}

// placementHold says why svc must stay on its server for a move or restore of its volumes, "" when it may go. An app on
// an offline server may always go, or nothing could bring it back.
func (rt *Router) placementHold(ctx context.Context, svc store.DesiredService) (string, error) {
	if len(svc.Volumes) == 0 {
		return "", nil
	}
	if n, err := rt.offlineNodeFor(ctx, svc); err != nil {
		return "", err
	} else if n != nil {
		return "", nil
	}
	return rt.volumeWorkHold(ctx, svc.Name)
}

// applyPlainNodeMove updates name's node_id and tears down containers left
// on oldNodeID if it actually changed: the mechanics behind both
// handleSetAppNode and handleMoveAppWithVolumes' own no-volumes/same-node
// shortcut (apps_move_with_volumes.go), so there is exactly one place that
// performs an ordinary, no-volumes-involved placement change.
func (rt *Router) applyPlainNodeMove(ctx context.Context, name, oldNodeID, newNodeID string) error {
	// The move clears replica_nodes, so the old spread is read first to tear every holder down.
	var oldReplicas []string
	if svc, err := rt.apps.GetDesiredService(ctx, name); err == nil {
		oldReplicas = svc.ReplicaNodes
	}
	if err := rt.apps.UpdateServiceNode(ctx, name, newNodeID); err != nil {
		return err
	}
	if left := nodesLeftBehind(oldNodeID, oldReplicas, newNodeID); len(left) > 0 {
		rt.teardownServiceContainers(name, strings.Join(left, ","))
	}
	return nil
}

// nodesLeftBehind is the old home plus old replica nodes minus the new home, deduplicated.
func nodesLeftBehind(oldNodeID string, oldReplicas []string, newNodeID string) []string {
	var left []string
	for _, n := range append([]string{oldNodeID}, oldReplicas...) {
		if n != newNodeID && !slices.Contains(left, n) {
			left = append(left, n)
		}
	}
	return left
}

// setAppProjectRequest is PUT /api/v1/apps/{name}/project's body, the
// project-kind counterpart to setAppNodeRequest.
type setAppProjectRequest struct {
	// ProjectID is which project to move this app into; empty string
	// moves it back to "no project", the same convention
	// DesiredService.ProjectID's own doc comment establishes.
	ProjectID string `json:"project_id"`
}

// environmentLeftByProjectMove reports the app's environment when it belongs to a project the app
// is leaving, so its shared variables must not follow. Global environments stay.
func (rt *Router) environmentLeftByProjectMove(ctx context.Context, svc store.DesiredService, projectID string) (store.Environment, bool, error) {
	if svc.EnvironmentID == "" || svc.ProjectID == projectID || rt.environments == nil {
		return store.Environment{}, false, nil
	}
	env, err := rt.environments.GetEnvironment(ctx, svc.EnvironmentID)
	if errors.Is(err, store.ErrEnvironmentNotFound) {
		return store.Environment{}, false, nil
	}
	if err != nil {
		return store.Environment{}, false, err
	}
	global := env.Scope == store.EnvironmentScopeGlobal || env.ProjectID == store.GlobalProjectID
	return env, !global && env.ProjectID != projectID, nil
}

// handleSetAppProject handles PUT /api/v1/apps/{name}/project
// (projects.go): the only way an existing app's project assignment
// actually changes, see appResource's own ProjectID field doc comment.
// A non-empty project_id is checked against the real project registry
// first, the same shape handleSetAppNode already establishes for
// node_id, so a typo'd or already-deleted project id fails loudly here
// with a 400 rather than silently being written.
func (rt *Router) handleSetAppProject(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")

	var req setAppProjectRequest
	if !decodeReq(w, r, &req) {
		return
	}

	if err := rt.authorizeProjectRef(r, AbilityWrite, req.ProjectID); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusBadRequest, "unknown project_id")
			return
		}
		rt.internalError(w, "api: set app project: look up project failed", err, slog.String("project_id", req.ProjectID))
		return
	}

	if !rt.authorizeAgentDestination(w, r, req.ProjectID) {
		return
	}

	svc, err := rt.apps.GetDesiredService(r.Context(), name)
	if errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: set app project: load failed", err, slog.String("name", name))
		return
	}
	env, leaves, err := rt.environmentLeftByProjectMove(r.Context(), *svc, req.ProjectID)
	if err != nil {
		rt.internalError(w, "api: set app project: load environment failed", err, slog.String("name", name))
		return
	}
	if leaves && (env.Protected || rt.riskyDeployGate(r.Context(), env)) {
		writeError(w, http.StatusConflict, "this app is in a protected environment of its current project: move it out of that environment first")
		return
	}

	if leaves {
		// Leaving an environment is frozen like any environment move; override through that move.
		if _, ok := rt.freezeGate(w, r, name, freezeOverride{}); !ok {
			return
		}
	}

	quotaRelease, quotaOK := rt.admitAppMoveQuota(w, r, name, req.ProjectID)
	if !quotaOK {
		return
	}
	defer quotaRelease()
	if req.ProjectID != svc.ProjectID {
		release, ok := rt.holdBindMountJoinOrWrite(w, r, name, req.ProjectID, "")
		if !ok {
			return
		}
		defer release()
	}

	// Cleared before the project changes, so a failure on either write can be retried.
	if leaves {
		move := environmentMove{kind: environmentMoveApp, name: name, currentID: env.ID}
		if err := rt.applyEnvironmentMove(r.Context(), move.kind, name, ""); err != nil {
			rt.writeMoveError(w, move, err)
			return
		}
		rt.recordMoveEvent(r, move, env, store.Environment{})
	}

	if err := rt.apps.UpdateServiceProject(r.Context(), name, req.ProjectID); errors.Is(err, store.ErrServiceNotFound) {
		writeError(w, http.StatusNotFound, "app not found")
		return
	} else if err != nil {
		rt.internalError(w, "api: set app project failed", err, slog.String("name", name))
		return
	}
	rt.reloadAndWriteApp(w, r, name, "set app project")
}
