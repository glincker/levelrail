package api

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/syslogin"
	"github.com/glincker/levelrail/internal/telemetry"
)

const logAlertPreviewRange = 24 * time.Hour

// Root only: these rules read server, hub, syslog and every app's logs, and
// their samples leave through notification channels.
func (rt *Router) registerLogAlertRoutes(mux *http.ServeMux) {
	// ref: fc2996c13012
	mux.HandleFunc("GET /api/v1/log-alerts", rt.requireAbility(AbilityRoot, rt.handleListLogAlerts))
	mux.HandleFunc("POST /api/v1/log-alerts", rt.requireAbility(AbilityRoot, rt.handleCreateLogAlert))
	mux.HandleFunc("DELETE /api/v1/log-alerts/{id}", rt.requireAbility(AbilityRoot, rt.handleDeleteLogAlert))
	mux.HandleFunc("POST /api/v1/log-alerts/preview", rt.requireAbility(AbilityRoot, rt.handlePreviewLogAlert))
}

// LogTargets resolves a scope against what exists now, so a deleted app or
// server drops out and an emptied selection reads nothing.
func (rt *Router) LogTargets(ctx context.Context, sources []string, sel alerting.LogSelector) ([]alerting.LogTarget, int, error) {
	servers, nodes, err := rt.logScopeServers(ctx, sel.Servers)
	if err != nil {
		return nil, 0, err
	}
	var out []alerting.LogTarget
	if slices.Contains(sources, alerting.LogSourceApp) {
		names, err := rt.logScopeApps(ctx, sel, servers)
		if err != nil {
			return nil, 0, err
		}
		for _, name := range names {
			out = append(out, alerting.LogTarget{Source: alerting.LogSourceApp, Label: name, ResourceID: resourceIDForApp(name)})
		}
	}
	if slices.Contains(sources, alerting.LogSourceNode) {
		for _, n := range nodes {
			out = append(out, alerting.LogTarget{Source: alerting.LogSourceNode, Label: n.Name, ResourceID: nodeResourceID(n.ID)})
		}
	}
	skipped := 0
	if limit := rt.runtimeSettings.LogSearchAllLimits(ctx).MaxApps; len(out) > limit {
		skipped, out = len(out)-limit, out[:limit]
	}
	if slices.Contains(sources, alerting.LogSourceHub) {
		out = append(out, alerting.LogTarget{Source: alerting.LogSourceHub})
	}
	if slices.Contains(sources, alerting.LogSourceSyslog) {
		out = append(out, alerting.LogTarget{Source: alerting.LogSourceSyslog, ResourceID: syslogin.ResourceID})
	}
	return out, skipped, nil
}

// logScopeServers returns the chosen server ids (nil when not narrowed) and nodes.
func (rt *Router) logScopeServers(ctx context.Context, want []string) (map[string]bool, []store.Node, error) {
	var all []store.Node
	if rt.nodes != nil {
		var err error
		if all, err = rt.nodes.ListNodes(ctx); err != nil {
			return nil, nil, fmt.Errorf("list servers: %w", err)
		}
	}
	if len(want) == 0 {
		return nil, all, nil
	}
	ids := map[string]bool{}
	var picked []store.Node
	for _, n := range all {
		if slices.Contains(want, n.ID) || slices.Contains(want, n.Name) {
			ids[n.ID] = true
			picked = append(picked, n)
		}
	}
	return ids, picked, nil
}

func (rt *Router) logScopeApps(ctx context.Context, sel alerting.LogSelector, servers map[string]bool) ([]string, error) {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list apps: %w", err)
	}
	var names []string
	for _, s := range svcs {
		if (len(sel.Apps) > 0 && !slices.Contains(sel.Apps, s.Name)) ||
			(sel.Project != "" && s.ProjectID != sel.Project) ||
			(servers != nil && !servers[s.NodeID]) {
			continue
		}
		names = append(names, s.Name)
	}
	if sel.Tag != "" {
		tags, err := rt.tags.ListTagsForApps(ctx, names)
		if err != nil {
			return nil, fmt.Errorf("list tags: %w", err)
		}
		names = slices.DeleteFunc(names, func(name string) bool {
			return !slices.ContainsFunc(tags[name], func(t store.Tag) bool { return t.Name == sel.Tag })
		})
	}
	slices.Sort(names)
	return names, nil
}

// ReadLogTarget reads the newest lines of one target.
func (rt *Router) ReadLogTarget(ctx context.Context, t alerting.LogTarget, from, to time.Time, query string, limit int) ([]telemetry.LogEntry, bool, error) {
	if t.Source == alerting.LogSourceHub {
		if rt.auditLog == nil {
			return nil, false, errors.New("hub activity is not recorded")
		}
		rows, err := rt.auditLog.ListAuditEntries(ctx, limit, nil, store.AuditEntryFilter{Search: query, Since: from, Until: to})
		if err != nil {
			return nil, false, fmt.Errorf("read hub activity: %w", err)
		}
		out := make([]telemetry.LogEntry, 0, len(rows))
		for _, a := range rows {
			ts, err := time.Parse(time.RFC3339Nano, a.CreatedAt)
			if err != nil {
				continue
			}
			out = append(out, telemetry.LogEntry{Stream: "audit", Timestamp: ts, Message: fmt.Sprintf("%s %s %d by %s", a.Method, a.Path, a.StatusCode, a.ActorName)})
		}
		return out, len(rows) >= limit, nil
	}
	if rt.telemetry == nil {
		return nil, false, errors.New("telemetry is not configured")
	}
	return telemetry.QueryLogsBounded(ctx, rt.telemetry, t.ResourceID, from, to, query, limit)
}

// handleListLogAlerts lists the server wide log alert rules.
func (rt *Router) handleListLogAlerts(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}
	rules, err := rt.alertRules.ListRulesForResource(r.Context(), alerting.LogScopeResource)
	if err != nil {
		rt.internalError(w, "api: list log alerts", err)
		return
	}
	out := make([]ruleResource, 0, len(rules))
	for _, rl := range rules {
		res := toRuleResource(rl)
		res.NotifyURL = rt.notifyTargetFor(r, rl.NotifyKind, rl.NotifyURL)
		out = append(out, res)
	}
	writeJSON(w, http.StatusOK, out)
}

// logAlertRule validates a scoped rule body.
func logAlertRule(req ruleResource, id string) (alerting.Rule, error) {
	if req.Kind != string(alerting.KindLogPattern) && req.Kind != string(alerting.KindLogLevelRate) {
		return alerting.Rule{}, errors.New("kind must be log_pattern or log_level_rate")
	}
	if req.Action != "" {
		return alerting.Rule{}, errors.New("a rule over several sources cannot run an app action")
	}
	req.ResourceID = alerting.LogScopeResource
	return req.toRule(id)
}

// handleCreateLogAlert adds a log alert rule over apps, servers, the hub or syslog.
func (rt *Router) handleCreateLogAlert(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}
	var req ruleResource
	if !decodeReq(w, r, &req) {
		return
	}
	id, err := alerting.NewRuleID()
	if err != nil {
		rt.internalError(w, "api: create log alert: generate id", err)
		return
	}
	rule, err := logAlertRule(req, id)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.validateAlertRuleReferences(w, r, "", "create log alert", rule) {
		return
	}
	if err := rt.alertRules.SaveRule(r.Context(), rule); err != nil {
		rt.internalError(w, "api: create log alert", err, slog.String("rule_id", id))
		return
	}
	saved, err := rt.alertRules.GetRule(r.Context(), id)
	if err != nil {
		rt.internalError(w, "api: create log alert: reload", err, slog.String("rule_id", id))
		return
	}
	rt.changes.Publish(changeAlerts, "")
	res := toRuleResource(*saved)
	res.NotifyURL = rt.notifyTargetFor(r, saved.NotifyKind, saved.NotifyURL)
	res.Warnings = ruleWarnings(*saved)
	writeJSON(w, http.StatusCreated, res)
}

// handleDeleteLogAlert removes a server wide log alert rule.
func (rt *Router) handleDeleteLogAlert(w http.ResponseWriter, r *http.Request) {
	if rt.alertRules == nil {
		writeError(w, http.StatusNotImplemented, "alerting is not configured on this control plane")
		return
	}
	id := r.PathValue("id")
	rule, err := rt.alertRules.GetRule(r.Context(), id)
	if errors.Is(err, alerting.ErrRuleNotFound) || (err == nil && rule.ResourceID != alerting.LogScopeResource) {
		writeError(w, http.StatusNotFound, "alert rule not found")
		return
	}
	if err != nil {
		rt.internalError(w, "api: delete log alert: load", err, slog.String("rule_id", id))
		return
	}
	if err := rt.alertRules.DeleteRule(r.Context(), id); err != nil {
		rt.internalError(w, "api: delete log alert", err, slog.String("rule_id", id))
		return
	}
	rt.changes.Publish(changeAlerts, "")
	w.WriteHeader(http.StatusNoContent)
}

type logAlertPreviewSource struct {
	Source  string `json:"source"`
	Lines   int    `json:"lines"`
	Matched int    `json:"matched"`
}

type logAlertPreviewResponse struct {
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
	Matched int       `json:"matched"`
	// Fires counts the look-back windows in the range that would have met the threshold.
	Fires   int                     `json:"fires"`
	Sources []logAlertPreviewSource `json:"sources"`
	Silent  []string                `json:"silent"`
	Samples []string                `json:"samples"`
	Partial bool                    `json:"partial"`
}

// handlePreviewLogAlert replays a rule over the last day with the same read
// and match the evaluator uses, without saving it.
func (rt *Router) handlePreviewLogAlert(w http.ResponseWriter, r *http.Request) {
	var req ruleResource
	if !decodeReq(w, r, &req) {
		return
	}
	if req.Name == "" {
		req.Name = "preview"
	}
	rule, err := logAlertRule(req, "preview")
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if !rt.validateAlertRuleReferences(w, r, "", "preview log alert", rule) {
		return
	}
	cfg := *rule.LogRule
	to := time.Now().UTC()
	from := to.Add(-min(logAlertPreviewRange, rt.runtimeSettings.LogSearchAllLimits(r.Context()).MaxWindow))
	read, err := alerting.ReadLogScope(r.Context(), rt, cfg, from, to, rt.runtimeSettings.LogSearchExportLimits(r.Context()).MaxRows)
	if err != nil {
		rt.internalError(w, "api: preview log alert", err)
		return
	}
	res, err := previewLogRule(rule.Kind, cfg, read, from, to, alerting.LogRulePolicyFromEnv())
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func previewLogRule(kind alerting.Kind, cfg alerting.LogRuleConfig, read alerting.LogScopeRead, from, to time.Time, policy alerting.LogRulePolicy) (logAlertPreviewResponse, error) {
	out := logAlertPreviewResponse{From: from, To: to, Sources: []logAlertPreviewSource{}, Silent: append([]string{}, read.Silent...), Samples: []string{}, Partial: read.Partial()}
	all, err := alerting.MatchLogRule(kind, cfg, read.Entries, false, to, policy)
	if err != nil {
		return out, err
	}
	out.Matched = all.Matched
	out.Samples = append(out.Samples, all.Samples...)

	bySource := map[string][]telemetry.LogEntry{}
	for _, e := range read.Entries {
		bySource[e.ResourceID] = append(bySource[e.ResourceID], e)
	}
	for name, entries := range bySource {
		m, err := alerting.MatchLogRule(kind, cfg, entries, false, to, policy)
		if err != nil {
			return out, err
		}
		out.Sources = append(out.Sources, logAlertPreviewSource{Source: name, Lines: len(entries), Matched: m.Matched})
	}
	slices.SortFunc(out.Sources, func(a, b logAlertPreviewSource) int { return b.Matched - a.Matched })

	window := cfg.Window()
	start := 0
	for at := from.Add(window); !at.After(to); at = at.Add(window) {
		end := start
		for end < len(read.Entries) && !read.Entries[end].Timestamp.After(at) {
			end++
		}
		m, err := alerting.MatchLogRule(kind, cfg, read.Entries[start:end], false, at, policy)
		if err != nil {
			return out, err
		}
		if m.Satisfied {
			out.Fires++
		}
		start = end
	}
	return out, nil
}
