package api

import (
	"net/http"
	"strings"
	"time"
)

const (
	envAgentSessionGap     = "APP_AGENT_SESSION_GAP"
	defaultAgentSessionGap = 30 * time.Minute

	reversalExact        = "exact"
	reversalRestorePoint = "restore point"
	reversalNone         = "none"
)

type agentSessionStep struct {
	CreatedAt string `json:"created_at"`
	Method    string `json:"method"`
	Path      string `json:"path"`
	Risk      string `json:"risk,omitempty"`
	Reversal  string `json:"reversal"`
	// Command is the CLI arguments that reverse the step, without the program name.
	Command string `json:"command,omitempty"`
	Note    string `json:"note,omitempty"`
}

type agentSitting struct {
	StartedAt string             `json:"started_at"`
	EndedAt   string             `json:"ended_at"`
	Steps     []agentSessionStep `json:"steps"`
}

type agentSessionPlan struct {
	Grouping string         `json:"grouping"`
	Sessions []agentSitting `json:"sessions"`
	// Truncated means the oldest sitting may be missing earlier steps.
	Truncated bool `json:"truncated"`
}

// handleGetAgentSessionPlan lists what reversing each sitting of one agent would take. It executes nothing.
// It takes the timeline's filters: since, until, limit, before.
func (rt *Router) handleGetAgentSessionPlan(w http.ResponseWriter, r *http.Request) {
	// ref: d9d327b4180e
	a, ok := rt.loadAgentFor(w, r)
	if !ok {
		return
	}
	limit, before, filter, ok := parseAuditLogQuery(w, r)
	if !ok {
		return
	}
	filter.NonHumanOnly, filter.AgentID = true, a.ID
	entries, err := rt.auditLog.ListAuditEntries(r.Context(), limit, before, filter)
	if err != nil {
		rt.internalError(w, "api: agent session plan failed", err)
		return
	}
	rows := toAgentActivity(entries)
	rt.addTimelineUndo(r.Context(), rows)
	gap := envDuration(envAgentSessionGap, defaultAgentSessionGap)
	writeJSON(w, http.StatusOK, agentSessionPlan{
		Grouping:  "a guess: changes less than " + gap.String() + " apart are shown as one sitting",
		Sessions:  groupAgentSittings(rows, gap),
		Truncated: len(entries) == limit,
	})
}

// groupAgentSittings keeps successful changes only. rows are newest first, and so is the result.
func groupAgentSittings(rows []agentActivityEntryResource, gap time.Duration) []agentSitting {
	out := []agentSitting{}
	var newer time.Time
	for i := range rows {
		e := &rows[i]
		if e.Method == http.MethodGet || e.Method == http.MethodHead || e.StatusCode >= http.StatusBadRequest {
			continue
		}
		at, err := time.Parse(time.RFC3339Nano, e.CreatedAt)
		if err != nil {
			continue
		}
		if len(out) == 0 || newer.Sub(at) > gap {
			out = append(out, agentSitting{EndedAt: e.CreatedAt})
		}
		newer = at
		s := &out[len(out)-1]
		s.StartedAt = e.CreatedAt
		s.Steps = append(s.Steps, sessionStep(e))
	}
	return out
}

func sessionStep(e *agentActivityEntryResource) agentSessionStep {
	step := agentSessionStep{CreatedAt: e.CreatedAt, Method: e.Method, Path: e.Path, Risk: e.Risk, Reversal: reversalNone}
	if e.Undo == nil {
		return step
	}
	parts := strings.Split(strings.TrimPrefix(e.Undo.Path, "/api/v1/"), "/")
	switch {
	// apps/{name}/deploys/{id}/rollback
	case e.Undo.Kind == "rollback" && len(parts) == 5:
		step.Reversal = reversalExact
		step.Command = "apps deploys rollback-to " + parts[1] + " " + e.Undo.TargetID
		step.Note = "returns the image of the earlier deploy; variables and data stay as they are"
	// recently-deleted/{kind}/{name}/restore
	case e.Undo.Kind == "restore" && len(parts) == 4:
		step.Reversal = reversalRestorePoint
		step.Command = "apps recently-deleted restore " + parts[1] + " " + parts[2]
		step.Note = "brings it back from its saved configuration"
	}
	return step
}
