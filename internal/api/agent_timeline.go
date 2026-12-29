package api

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/glincker/levelrail/internal/lazyre"
	"github.com/glincker/levelrail/internal/store"
)

// Risk classes a timeline entry can carry.
const (
	timelineRiskDeploy   = "deploy"
	timelineRiskRollback = "rollback"
	timelineRiskDelete   = "delete"
	timelineRiskConfig   = "config"
)

var (
	timelineDeployPath   = lazyre.New(`^/api/v1/apps/([^/]+)/(deploys|deploys/from-cache|promote)$`)
	timelineRollbackPath = lazyre.New(`^/api/v1/apps/([^/]+)/deploys/[^/]+/rollback$`)
	timelineDeletePath   = lazyre.New(`^/api/v1/(apps|databases)/([^/]+)$`)
	timelineConfigPath   = lazyre.New(`^/api/v1/apps/([^/]+)/(env|config|settings)`)
)

// timelineMatchWindow bounds how far a deploy attempt may start from its audit row to count as that row's deploy.
const timelineMatchWindow = 2 * time.Minute

// agentUndoResource is a ready call that reverses a risky agent action; absent when nothing recorded can.
type agentUndoResource struct {
	Kind   string `json:"kind"`
	Method string `json:"method"`
	Path   string `json:"path"`
	// TargetID is the earlier deploy a rollback returns to.
	TargetID string `json:"target_id,omitempty"`
}

func timelineRisk(method, path string) (risk, kind, name string) {
	// ref: b44b91ff9368
	switch {
	case method == http.MethodPost && timelineRollbackPath.MatchString(path):
		return timelineRiskRollback, "app", timelineRollbackPath.FindStringSubmatch(path)[1]
	case method == http.MethodPost && timelineDeployPath.MatchString(path):
		return timelineRiskDeploy, "app", timelineDeployPath.FindStringSubmatch(path)[1]
	case method == http.MethodDelete && timelineDeletePath.MatchString(path):
		m := timelineDeletePath.FindStringSubmatch(path)
		kind = store.RecentlyDeletedApp
		if m[1] == "databases" {
			kind = store.RecentlyDeletedDatabase
		}
		return timelineRiskDelete, kind, m[2]
	case method != http.MethodGet && timelineConfigPath.MatchString(path):
		return timelineRiskConfig, "app", timelineConfigPath.FindStringSubmatch(path)[1]
	}
	return "", "", ""
}

// addTimelineUndo marks risky rows and attaches the undo that recorded state allows: the deploy before a
// deploy or rollback, or the recently deleted restore for a delete. It never creates a snapshot.
func (rt *Router) addTimelineUndo(ctx context.Context, rows []agentActivityEntryResource) {
	attempts := rt.timelineAttempts(ctx, rows)
	for i := range rows {
		e := &rows[i]
		if e.StatusCode >= http.StatusBadRequest {
			continue
		}
		risk, kind, name := timelineRisk(e.Method, e.Path)
		e.Risk = risk
		switch risk {
		case timelineRiskDelete:
			if _, err := rt.liveDeleted(ctx, kind, name); err == nil {
				e.Undo = &agentUndoResource{Kind: "restore", Method: http.MethodPost, Path: "/api/v1/recently-deleted/" + kind + "/" + name + "/restore"}
			}
		case timelineRiskDeploy, timelineRiskRollback:
			list := attempts[name]
			if prev := previousGoodDeploy(list, e.CreatedAt); prev != "" {
				e.Undo = &agentUndoResource{Kind: "rollback", Method: http.MethodPost, Path: "/api/v1/apps/" + name + "/deploys/" + prev + "/rollback", TargetID: prev}
			}
		}
	}
}

type deployAttemptKeyLister interface {
	ListDeployAttemptKeysByService(ctx context.Context, names []string) (map[string][]store.DeployAttempt, error)
}

// timelineAttempts reads the history of every app a deploy or rollback row names, in one call.
func (rt *Router) timelineAttempts(ctx context.Context, rows []agentActivityEntryResource) map[string][]store.DeployAttempt {
	seen := map[string]bool{}
	var names []string
	for i := range rows {
		risk, _, name := timelineRisk(rows[i].Method, rows[i].Path)
		if rows[i].StatusCode < http.StatusBadRequest && (risk == timelineRiskDeploy || risk == timelineRiskRollback) && !seen[name] {
			seen[name] = true
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return nil
	}
	if lister, ok := rt.deployAttempts.(deployAttemptKeyLister); ok {
		out, err := lister.ListDeployAttemptKeysByService(ctx, names)
		if err == nil {
			return out
		}
		rt.logger.Warn("api: agent timeline: batch deploy attempts failed", slog.String("error", err.Error()))
	}
	out := make(map[string][]store.DeployAttempt, len(names))
	for _, name := range names {
		out[name], _ = rt.deployAttempts.ListDeployAttempts(ctx, name)
	}
	return out
}

// previousGoodDeploy returns the newest succeeded attempt that started before the attempt this audit row caused.
// attempts are newest first.
func previousGoodDeploy(attempts []store.DeployAttempt, createdAt string) string {
	at, err := time.Parse(time.RFC3339Nano, createdAt)
	if err != nil {
		return ""
	}
	caused := -1
	best := timelineMatchWindow
	for i, a := range attempts {
		d := at.Sub(a.StartedAt)
		if d < 0 {
			d = -d
		}
		if d <= best {
			best, caused = d, i
		}
	}
	if caused < 0 {
		return ""
	}
	for _, a := range attempts[caused+1:] {
		if a.Status == store.DeployAttemptStatusSucceeded {
			return a.ID
		}
	}
	return ""
}

// handleGetAgentTimeline returns everything one agent did, newest first,
// with an undo for each risky action that has one. Filters: since, until (RFC3339), limit, before.
func (rt *Router) handleGetAgentTimeline(w http.ResponseWriter, r *http.Request) {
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
		rt.internalError(w, "api: agent timeline failed", err)
		return
	}
	rows := toAgentActivity(entries)
	rt.addTimelineUndo(r.Context(), rows)
	writeJSON(w, http.StatusOK, rows)
}
