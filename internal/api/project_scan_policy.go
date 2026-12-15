package api

import (
	"context"
	"errors"
	"net/http"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/supplychain"
)

// AuditActionScanPolicyChanged names the audit row for a project scan policy change.
const AuditActionScanPolicyChanged = "project.supply_chain_policy.changed"

// projectScanPolicies is the optional project half of the supply chain service.
type projectScanPolicies interface {
	ProjectPolicy(ctx context.Context, projectID string) (supplychain.GateMode, bool, error)
	SaveProjectPolicy(ctx context.Context, projectID, policy string) (supplychain.GateMode, bool, error)
}

type projectScanPolicyResource struct {
	ProjectID string `json:"project_id"`
	// Policy is off, warn or enforce, or empty when apps follow the instance default.
	Policy string `json:"policy"`
	Gate   string `json:"gate"`
	Set    bool   `json:"set"`
}

type projectScanPolicyRequest struct {
	Policy string `json:"policy"`
}

func newProjectScanPolicyResource(id string, g supplychain.GateMode, set bool) projectScanPolicyResource {
	// ref: 952dd467aafe
	out := projectScanPolicyResource{ProjectID: id, Set: set}
	if set {
		out.Policy, out.Gate = supplychain.PolicyWord(g), string(g)
	}
	return out
}

func (rt *Router) projectScanTarget(w http.ResponseWriter, r *http.Request) (projectScanPolicies, string, bool) {
	svc, ok := rt.supplyChain.(projectScanPolicies)
	if !ok {
		writeError(w, http.StatusNotImplemented, "supply chain visibility is not configured on this control plane")
		return nil, "", false
	}
	id := r.PathValue("id")
	if _, err := rt.projects.GetProject(r.Context(), id); err != nil {
		if errors.Is(err, store.ErrProjectNotFound) {
			writeError(w, http.StatusNotFound, "project not found")
		} else {
			rt.internalError(w, "api: project scan policy: load project", err)
		}
		return nil, "", false
	}
	return svc, id, true
}

// handleGetProjectScanPolicy returns the scan policy a project hands to its apps.
func (rt *Router) handleGetProjectScanPolicy(w http.ResponseWriter, r *http.Request) {
	svc, id, ok := rt.projectScanTarget(w, r)
	if !ok {
		return
	}
	g, set, err := svc.ProjectPolicy(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: project scan policy: load", err)
		return
	}
	writeJSON(w, http.StatusOK, newProjectScanPolicyResource(id, g, set))
}

// handlePutProjectScanPolicy sets or clears the scan policy a project hands to its apps.
func (rt *Router) handlePutProjectScanPolicy(w http.ResponseWriter, r *http.Request) {
	svc, id, ok := rt.projectScanTarget(w, r)
	if !ok || !rt.mayAdminProject(w, r, id) {
		return
	}
	var req projectScanPolicyRequest
	if !decodeReq(w, r, &req) {
		return
	}
	g, set, err := svc.SaveProjectPolicy(r.Context(), id, req.Policy)
	if errors.Is(err, supplychain.ErrInvalid) {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if err != nil {
		rt.internalError(w, "api: project scan policy: save", err)
		return
	}
	rt.auditOrgAction(r, AuditActionScanPolicyChanged, id, map[string]any{"project_id": id, "policy": req.Policy})
	writeJSON(w, http.StatusOK, newProjectScanPolicyResource(id, g, set))
}
