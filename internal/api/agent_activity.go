package api

import (
	"net/http"
	"regexp"

	"github.com/glincker/levelrail/internal/store"
)

var approvalDecisionPath = regexp.MustCompile(`/deploy-approvals/([^/]+)/(approve|reject)$`)

// agentActivityEntryResource is an audit row plus the deploy approval it decided, if any.
type agentActivityEntryResource struct {
	auditLogEntryResource
	ApprovalID       string `json:"approval_id,omitempty"`
	ApprovalDecision string `json:"approval_decision,omitempty"`
}

// handleListAgentActivity returns the audit rows made by tokens, MCP and API clients and AI agents, newest first, taking the audit log's own filters.
func (rt *Router) handleListAgentActivity(w http.ResponseWriter, r *http.Request) {
	// ref: 3c0bfa773413
	limit, before, filter, ok := parseAuditLogQuery(w, r)
	if !ok {
		return
	}
	filter.NonHumanOnly = true
	entries, err := rt.auditLog.ListAuditEntries(r.Context(), limit, before, filter)
	if err != nil {
		rt.internalError(w, "api: list agent activity failed", err)
		return
	}
	writeJSON(w, http.StatusOK, toAgentActivity(entries))
}

func toAgentActivity(entries []store.AuditEntry) []agentActivityEntryResource {
	out := make([]agentActivityEntryResource, len(entries))
	for i, e := range entries {
		out[i] = agentActivityEntryResource{auditLogEntryResource: toAuditLogEntryResource(e)}
		if m := approvalDecisionPath.FindStringSubmatch(e.Path); m != nil {
			out[i].ApprovalID, out[i].ApprovalDecision = m[1], m[2]
		}
	}
	return out
}
