package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/k8sconn"
	"github.com/glincker/levelrail/internal/store"
)

const (
	auditK8sRolloutUndone       = "k8s_deployment.rollout_undone"
	auditK8sRolloutUndoRefused  = "k8s_deployment.rollout_undo_refused"
	auditK8sRolloutUndoFailed   = "k8s_deployment.rollout_undo_failed"
	k8sRolloutUndoMaxBodyBytes  = 4 << 10
	k8sRolloutUndoRevisionLabel = "revision"
)

type k8sRevisionRow struct {
	Revision      int    `json:"revision"`
	Image         string `json:"image"`
	Created       string `json:"created"`
	ReadyReplicas int    `json:"ready_replicas"`
	Current       bool   `json:"current"`
}

type k8sRolloutHistoryResponse struct {
	App       string           `json:"app"`
	Namespace string           `json:"namespace"`
	Revisions []k8sRevisionRow `json:"revisions"`
}

type k8sRolloutUndoRequest struct {
	Revision int `json:"revision"`
}

type k8sRolloutUndoResponse struct {
	App       string `json:"app"`
	Namespace string `json:"namespace"`
	Revision  int    `json:"revision"`
	Image     string `json:"image"`
}

// k8sRolloutTarget resolves the cluster row, deployment row and client for a rollout call.
// ok false means a response was already written.
func (rt *Router) k8sRolloutTarget(w http.ResponseWriter, r *http.Request) (c store.K8sCluster, d store.K8sDeployment, cl *k8sconn.Client, instance string, ok bool) {
	if !rt.k8sGate(w, r) || !rt.k8sDeploymentsReady(w) {
		return
	}
	ctx := r.Context()
	c, err := rt.k8sClusterRows.GetK8sCluster(ctx, r.PathValue("name"))
	if errors.Is(err, store.ErrK8sClusterNotFound) {
		writeError(w, http.StatusNotFound, "cluster not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get k8s cluster failed", err)
		return
	}
	d, err = rt.k8sDeploymentRows.GetK8sDeployment(ctx, c.Name, r.PathValue("app"))
	if errors.Is(err, store.ErrK8sDeploymentNotFound) {
		writeError(w, http.StatusNotFound, "deployment not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: get k8s deployment failed", err)
		return
	}
	cl, err = rt.loadK8sClient(ctx, c)
	if err != nil {
		writeError(w, http.StatusBadGateway, "cluster is unreachable or its credentials cannot be loaded")
		return
	}
	instance, err = rt.k8sDeploymentRows.K8sInstanceID(ctx)
	if err != nil {
		rt.internalError(w, "api: get k8s instance id failed", err)
		return
	}
	return c, d, cl, instance, true
}

// handleGetK8sRolloutHistory lists the ReplicaSet revisions the cluster still keeps.
func (rt *Router) handleGetK8sRolloutHistory(w http.ResponseWriter, r *http.Request) {
	_, d, cl, instance, ok := rt.k8sRolloutTarget(w, r)
	if !ok {
		return
	}
	revs, err := cl.RolloutHistory(r.Context(), d.Namespace, d.App, instance)
	if errors.Is(err, k8sconn.ErrRolloutTarget) {
		writeError(w, http.StatusNotFound, "deployment not found on the cluster")
		return
	}
	if err != nil {
		writeK8sCallError(w, err, "")
		return
	}
	rows := make([]k8sRevisionRow, 0, len(revs))
	for _, v := range revs {
		rows = append(rows, k8sRevisionRow{Revision: v.Revision, Image: v.Image, Created: v.Created, ReadyReplicas: v.ReadyReplicas, Current: v.Current})
	}
	writeJSON(w, http.StatusOK, k8sRolloutHistoryResponse{App: d.App, Namespace: d.Namespace, Revisions: rows})
}

// handleUndoK8sRollout returns a deployment to an earlier ReplicaSet revision. It is a deploy
// in effect, so the emergency lock and freeze windows apply.
func (rt *Router) handleUndoK8sRollout(w http.ResponseWriter, r *http.Request) {
	if !rt.k8sGate(w, r) {
		return
	}
	if rt.refuseIfEmergencyLocked(w, r) {
		return
	}
	if frozen, reason := rt.freezeStatus(r.Context(), r.PathValue("app")); frozen {
		writeError(w, http.StatusLocked, "deploys are frozen ("+reason+"); undo is refused until the window ends")
		return
	}
	var req k8sRolloutUndoRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, k8sRolloutUndoMaxBodyBytes)).Decode(&req); err != nil || req.Revision < 1 {
		writeError(w, http.StatusBadRequest, "a positive "+k8sRolloutUndoRevisionLabel+" is required")
		return
	}
	c, d, cl, instance, ok := rt.k8sRolloutTarget(w, r)
	if !ok {
		return
	}
	audit := k8sDeployAudit{App: d.App, Namespace: d.Namespace, Image: d.Image, Host: d.Host, Port: d.Port, Replicas: d.Replicas}
	unlock := lockK8sDeploy(c.Name, d.App)
	defer unlock()
	image, err := cl.UndoRollout(r.Context(), d.Namespace, d.App, instance, req.Revision)
	switch {
	case errors.Is(err, k8sconn.ErrRolloutTarget):
		writeError(w, http.StatusNotFound, "deployment not found on the cluster")
	case errors.Is(err, k8sconn.ErrRevisionGone):
		audit.Reason = "the revision is no longer kept by the cluster"
		rt.auditK8sDeploy(r, auditK8sRolloutUndoRefused, c.Name, audit, http.StatusNotFound)
		writeCodedError(w, http.StatusNotFound, errCodeK8sRevisionGone, "that revision is no longer kept by the cluster, so it cannot be restored")
	case errors.Is(err, k8sconn.ErrRevisionCurrent):
		audit.Reason = "the revision is already current"
		rt.auditK8sDeploy(r, auditK8sRolloutUndoRefused, c.Name, audit, http.StatusConflict)
		writeError(w, http.StatusConflict, "that revision is already the one running")
	case err != nil:
		audit.Reason = "the cluster did not complete the undo"
		rt.auditK8sDeploy(r, auditK8sRolloutUndoFailed, c.Name, audit, http.StatusBadGateway)
		writeK8sCallError(w, err, "")
	default:
		audit.Image = image
		rt.auditK8sDeploy(r, auditK8sRolloutUndone, c.Name, audit, http.StatusOK)
		writeJSON(w, http.StatusOK, k8sRolloutUndoResponse{App: d.App, Namespace: d.Namespace, Revision: req.Revision, Image: image})
	}
}
