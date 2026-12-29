package api

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

const (
	envAgentReportMaxRows     = "APP_AGENT_REPORT_MAX_ROWS"
	defaultAgentReportMaxRows = 20000
	agentReportPageRows       = 1000
	agentReportDefaultDays    = 7
	agentReportMaxDays        = 90
	agentReportMaxTargets     = 8
	agentHeldAction           = "agent.action.held"
	agentHeldActorPrefix      = "agent:"
)

type agentReportRow struct {
	Agent string `json:"agent"`
	// Requests counts every call; the other counts cover changing calls only.
	Requests int `json:"requests"`
	Changes  int `json:"changes"`
	Held     int `json:"held"`
	Refused  int `json:"refused"`
	Failed   int `json:"failed"`
	// Undone counts deploys later rolled back and deletes later restored.
	Undone   int      `json:"undone"`
	Targets  []string `json:"targets"`
	LastSeen string   `json:"last_seen"`
}

type agentReportResource struct {
	Days  int              `json:"days"`
	Since string           `json:"since"`
	Rows  []agentReportRow `json:"agents"`
	// Truncated means the row cap was reached and older activity is not counted.
	Truncated bool `json:"truncated"`
}

// handleGetAgentReport sums what each agent changed, had held, was refused and had undone. Read only.
func (rt *Router) handleGetAgentReport(w http.ResponseWriter, r *http.Request) {
	// ref: 34c40a7b7d07
	days := agentReportDefaultDays
	if v := r.URL.Query().Get("days"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 || n > agentReportMaxDays {
			writeError(w, http.StatusBadRequest, fmt.Sprintf("days must be between 1 and %d", agentReportMaxDays))
			return
		}
		days = n
	}
	since := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	entries, truncated, err := rt.agentReportEntries(r.Context(), since)
	if err != nil {
		rt.internalError(w, "api: agent report failed", err)
		return
	}
	writeJSON(w, http.StatusOK, agentReportResource{
		Days: days, Since: since.UTC().Format(time.RFC3339),
		Rows: buildAgentReport(entries), Truncated: truncated,
	})
}

// agentReportEntries reads newest first up to the row cap, humans included so their rollbacks are seen.
func (rt *Router) agentReportEntries(ctx context.Context, since time.Time) ([]store.AuditEntry, bool, error) {
	limit := envIntDefault(envAgentReportMaxRows, defaultAgentReportMaxRows)
	var out []store.AuditEntry
	var before *time.Time
	for len(out) < limit {
		page := min(agentReportPageRows, limit-len(out))
		rows, err := rt.auditLog.ListAuditEntries(ctx, page, before, store.AuditEntryFilter{Since: since})
		if err != nil {
			return nil, false, err
		}
		out = append(out, rows...)
		if len(rows) < page {
			return out, false, nil
		}
		t, err := time.Parse(time.RFC3339Nano, rows[len(rows)-1].CreatedAt)
		if err != nil {
			return out, true, nil
		}
		before = &t
	}
	return out, true, nil
}

func isAgentEntry(e store.AuditEntry) bool {
	return e.ActorType == "token" || e.ClientKind == "mcp" || e.ClientKind == "api" || e.AgentName != "" || e.OnBehalfOf != ""
}

// buildAgentReport takes entries newest first.
func buildAgentReport(entries []store.AuditEntry) []agentReportRow {
	rows := map[string]*agentReportRow{}
	targets := map[string]map[string]bool{}
	row := func(name, at string) *agentReportRow {
		a := rows[name]
		if a == nil {
			a = &agentReportRow{Agent: name, Targets: []string{}, LastSeen: at}
			rows[name], targets[name] = a, map[string]bool{}
		}
		return a
	}
	// The agent whose deploy or delete is the newest one not yet reverted, per target.
	pending := map[string]string{}
	for i := len(entries) - 1; i >= 0; i-- {
		e := entries[i]
		if e.Action == agentHeldAction {
			if name := strings.TrimPrefix(e.ActorName, agentHeldActorPrefix); name != "" {
				a := row(name, e.CreatedAt)
				a.Held++
				a.LastSeen = e.CreatedAt
			}
			continue
		}
		if e.ActorType == "system" {
			continue
		}
		var a *agentReportRow
		name := e.AgentName
		if name == "" {
			name = e.ActorName
		}
		if isAgentEntry(e) && name != "" {
			a = row(name, e.CreatedAt)
			a.Requests++
			a.LastSeen = e.CreatedAt
		}
		if e.Method == http.MethodGet || e.Method == http.MethodHead || e.Method == http.MethodOptions {
			continue
		}
		if e.StatusCode >= http.StatusBadRequest {
			if a != nil {
				countAgentFailure(a, e.StatusCode)
			}
			continue
		}
		if key := restoreTargetKey(e.Path); key != "" {
			markUndone(rows, pending, key)
			continue
		}
		risk, kind, target := timelineRisk(e.Method, e.Path)
		key := kind + "/" + target
		switch risk {
		case timelineRiskRollback:
			markUndone(rows, pending, key)
		case timelineRiskDeploy, timelineRiskDelete:
			// A newer deploy makes an earlier one no longer the thing a rollback reverts.
			delete(pending, key)
			if a != nil {
				pending[key] = name
			}
		}
		if a == nil {
			continue
		}
		a.Changes++
		if target != "" {
			targets[name][key] = true
		}
	}
	out := make([]agentReportRow, 0, len(rows))
	for name, a := range rows {
		// A held request is also audited as an accepted call, which changed nothing.
		a.Changes = max(0, a.Changes-a.Held)
		for t := range targets[name] {
			a.Targets = append(a.Targets, t)
		}
		sort.Strings(a.Targets)
		if len(a.Targets) > agentReportMaxTargets {
			a.Targets = a.Targets[:agentReportMaxTargets]
		}
		out = append(out, *a)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Changes != out[j].Changes {
			return out[i].Changes > out[j].Changes
		}
		return out[i].Agent < out[j].Agent
	})
	return out
}

func countAgentFailure(a *agentReportRow, status int) {
	switch status {
	case http.StatusUnauthorized, http.StatusForbidden, http.StatusConflict, http.StatusLocked, http.StatusTooManyRequests:
		a.Refused++
	default:
		a.Failed++
	}
}

func markUndone(rows map[string]*agentReportRow, pending map[string]string, key string) {
	if name, ok := pending[key]; ok {
		rows[name].Undone++
		delete(pending, key)
	}
}

// restoreTargetKey reads kind/name from a recently deleted restore call.
func restoreTargetKey(path string) string {
	parts := strings.Split(strings.TrimPrefix(path, "/api/v1/recently-deleted/"), "/")
	if !strings.HasPrefix(path, "/api/v1/recently-deleted/") || len(parts) != 3 || parts[2] != "restore" {
		return ""
	}
	return strings.TrimSuffix(parts[0], "s") + "/" + parts[1]
}
