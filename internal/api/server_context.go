package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/deploy"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/kit/untrusted"
)

const (
	serverContextDefaultBytes = 16384
	serverContextDefaultItems = 50
	serverContextNameLimit    = 160
	// Newest attempts searched for a good backup of one database.
	serverContextBackupLookback = 10
)

// serverContextText cleans one stored string before it reaches a model.
func serverContextText(s string) string {
	// ref: 4c2c021503f0
	return untrusted.Sanitize(scrubAgentText(s), serverContextNameLimit)
}

// handleGetServerContext handles GET /api/v1/server-context. Every section applies the rule of
// the route that already serves it, and carries names only: no values, addresses or log text.
func (rt *Router) handleGetServerContext(w http.ResponseWriter, r *http.Request) {
	r = rt.withReadCaller(r)
	now := time.Now()
	out, err := rt.buildServerContext(r, now)
	if err != nil {
		rt.internalError(w, "api: server context failed", err)
		return
	}
	maxBytes := serverContextDefaultBytes
	if rs := rt.RuntimeSettings(); rs != nil {
		if n := rs.Int(r.Context(), runtimesettings.KeyServerContextMaxBytes); n > 0 {
			maxBytes = n
		}
	}
	if err := fitServerContext(&out, maxBytes); err != nil {
		rt.internalError(w, "api: server context: size", err)
		return
	}
	rt.auditServerContext(r, out)
	writeJSON(w, http.StatusOK, out)
}

func (rt *Router) serverContextItems(ctx context.Context) int {
	if rs := rt.RuntimeSettings(); rs != nil {
		if n := rs.Int(ctx, runtimesettings.KeyServerContextMaxItems); n > 0 {
			return n
		}
	}
	return serverContextDefaultItems
}

// capSection keeps the first limit entries and records how many were dropped.
func capSection[T any](out *apiclient.ServerContext, section string, in []T, limit int) []T {
	if len(in) <= limit {
		return in
	}
	if out.Omitted == nil {
		out.Omitted = map[string]int{}
	}
	out.Omitted[section] += len(in) - limit
	return in[:limit]
}

func (rt *Router) buildServerContext(r *http.Request, now time.Time) (apiclient.ServerContext, error) {
	out := apiclient.ServerContext{
		Projects: []apiclient.ServerContextProject{}, Apps: []apiclient.ServerContextApp{},
		Databases: []apiclient.ServerContextDatabase{}, Domains: []apiclient.ServerContextDomain{},
		Servers: []apiclient.ServerContextServer{}, Problems: []apiclient.ServerContextProblem{},
		Freezes: []apiclient.ServerContextFreeze{}, Incident: []apiclient.ServerContextIncident{},
		GeneratedAt: now.UTC().Format(time.RFC3339),
	}
	abilities, policies, _, err := rt.callerScope(r)
	if err != nil {
		return out, fmt.Errorf("resolve caller: %w", err)
	}
	principalType, _, _, err := rt.callerPrincipal(r)
	if err != nil {
		return out, fmt.Errorf("resolve caller: %w", err)
	}
	held := slices.Clone(abilities)
	slices.Sort(held)
	out.Caller = apiclient.ServerContextCaller{Kind: principalType, Abilities: nonNil(held), LimitedByPolicies: len(policies) > 0}
	limit := rt.serverContextItems(r.Context())

	projects, err := rt.serverContextProjects(r)
	if err != nil {
		return out, err
	}
	projectNames := map[string]string{}
	for _, p := range projects {
		projectNames[p.ID] = serverContextText(p.Name)
		out.Projects = append(out.Projects, apiclient.ServerContextProject{Name: projectNames[p.ID]})
	}
	out.Projects = capSection(&out, "projects", out.Projects, limit)

	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return out, err
	}
	if err := rt.serverContextApps(r.Context(), &out, canSeeApp, projectNames, limit); err != nil {
		return out, err
	}
	if err := rt.serverContextDatabases(r, &out, projectNames, limit, now); err != nil {
		return out, err
	}

	domains, err := rt.domains.ListServiceDomains(r.Context())
	if err != nil {
		return out, fmt.Errorf("list domains: %w", err)
	}
	for _, d := range domains {
		if canSeeApp(d.ServiceName) {
			out.Domains = append(out.Domains, apiclient.ServerContextDomain{Domain: serverContextText(d.Domain), App: serverContextText(d.ServiceName)})
		}
	}
	out.Domains = capSection(&out, "domains", out.Domains, limit)

	// Same rule as GET /api/v1/nodes, which is root only, plus its agent gate.
	if hasAbility(abilities, AbilityRoot) && rt.serverContextAgentMayRead(r, "GET /api/v1/nodes", AbilityRoot, abilities) {
		nodes, err := rt.nodes.ListNodes(r.Context())
		if err != nil {
			return out, fmt.Errorf("list nodes: %w", err)
		}
		for _, n := range nodes {
			out.Servers = append(out.Servers, apiclient.ServerContextServer{Name: serverContextText(n.Name), Status: string(n.Status), Schedulable: n.Schedulable})
		}
		out.Servers = capSection(&out, "servers", out.Servers, limit)
	} else {
		out.Unavailable = append(out.Unavailable, "servers")
	}

	// The attention feed and incidents are refused to agents without production reach.
	_, restricted := rt.restrictedAgent(r)
	if restricted {
		out.Unavailable = append(out.Unavailable, "problems")
	} else if err := rt.serverContextProblems(r, &out, limit, now); err != nil {
		return out, err
	}

	if err := rt.serverContextFreezes(r, &out, canSeeApp, limit, now); err != nil {
		return out, err
	}
	// Same rule as GET /api/v1/incidents: sensitive read on the status page, then per incident sight.
	if restricted || rt.incidents == nil || !authorizeResource(abilities, policies, AbilityReadSensitive, incidentsResource(r)) ||
		!rt.serverContextAgentMayRead(r, "GET /api/v1/incidents", AbilityReadSensitive, abilities) {
		out.Unavailable = append(out.Unavailable, "incidents")
		return out, nil
	}
	return out, rt.serverContextIncidents(r, &out, limit)
}

// serverContextAgentMayRead runs the agent gate of the source route. An agent also needs the base
// ability, so an Allow policy cannot lift it. Callers that are not agents pass, failures refuse.
func (rt *Router) serverContextAgentMayRead(r *http.Request, pattern, ability string, abilities []string) bool {
	rec, err := rt.callerTokenRecord(r)
	if err == nil && (rec == nil || (rec.AgentID == "" && rec.AgentName == "")) {
		return true
	}
	var reason string
	if err == nil {
		if rt.aiControl == nil || !hasAbility(abilities, ability) {
			return false
		}
		req := agentRequest{Ability: ability, Method: http.MethodGet, Path: routePath(pattern), Pattern: pattern}
		reason, err = rt.agentAccessRefusal(r.Context(), rec, req)
	}
	if err != nil {
		rt.logger.Error("api: server context agent gate failed", slog.String("pattern", pattern), slog.Any("error", err))
		return false
	}
	return reason == ""
}

// auditServerContext records a read that disclosed servers or incidents, as their own routes do.
func (rt *Router) auditServerContext(r *http.Request, out apiclient.ServerContext) {
	var required string
	switch {
	case len(out.Servers) > 0:
		required = AbilityRoot
	case len(out.Incident) > 0:
		required = AbilityReadSensitive
	default:
		return
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		rt.logger.Warn("api: server context audit: resolve caller", slog.Any("error", err))
		return
	}
	var tokenName string
	if rec, err := rt.callerTokenRecord(r); err == nil && rec != nil {
		tokenName = rec.Name
	}
	actorType := auditActorType(principalType)
	rt.recordAudit(r.Context(), r, required, actorType, principalID, rt.auditActorName(r.Context(), actorType, principalID, tokenName), http.StatusOK)
}

func (rt *Router) serverContextProblems(r *http.Request, out *apiclient.ServerContext, limit int, now time.Time) error {
	abilities, err := rt.callerAbilities(r)
	if err != nil {
		return fmt.Errorf("resolve caller abilities: %w", err)
	}
	for _, it := range rt.attentionFeedItems(r, abilities, now) {
		out.Problems = append(out.Problems, apiclient.ServerContextProblem{
			Severity: it.Severity, Kind: it.Kind, Subject: serverContextText(it.Subject), Title: serverContextText(it.Title),
		})
	}
	out.Problems = capSection(out, "problems", out.Problems, limit)
	return nil
}

// serverContextProjects applies the same filters as GET /api/v1/projects.
func (rt *Router) serverContextProjects(r *http.Request) ([]store.Project, error) {
	projects, err := rt.projects.ListProjects(r.Context())
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	if projects, err = rt.filterProjects(r, projects); err != nil {
		return nil, fmt.Errorf("filter projects: %w", err)
	}
	vis, err := rt.requestVisibility(r)
	if err != nil {
		return nil, fmt.Errorf("project visibility: %w", err)
	}
	if projects, err = rt.keepGrantedProjects(r.Context(), vis, projects); err != nil {
		return nil, fmt.Errorf("granted projects: %w", err)
	}
	return projects, nil
}

func (rt *Router) serverContextApps(ctx context.Context, out *apiclient.ServerContext, canSee func(string) bool, projects map[string]string, limit int) error {
	svcs, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return fmt.Errorf("list apps: %w", err)
	}
	var lastDeploy map[string]time.Time
	if src, ok := rt.deployAttempts.(latestDeployActivitySource); ok {
		if lastDeploy, err = src.LatestDeployActivity(ctx); err != nil {
			out.Unavailable = append(out.Unavailable, "recent_deploys")
		}
	}
	visible := svcs[:0:0]
	for _, s := range svcs {
		if canSee(s.Name) {
			visible = append(visible, s)
		}
	}
	// Most recently deployed first, so trimming keeps the recent changes.
	slices.SortStableFunc(visible, func(a, b store.DesiredService) int {
		if c := lastDeploy[b.Name].Compare(lastDeploy[a.Name]); c != 0 {
			return c
		}
		return strings.Compare(a.Name, b.Name)
	})
	for _, s := range visible {
		app := apiclient.ServerContextApp{Name: serverContextText(s.Name), Project: projects[s.ProjectID]}
		if at, ok := lastDeploy[s.Name]; ok {
			app.LastDeployAt = at.UTC().Format(time.RFC3339)
		}
		out.Apps = append(out.Apps, app)
	}
	out.Apps = capSection(out, "apps", out.Apps, limit)
	return nil
}

func (rt *Router) serverContextDatabases(r *http.Request, out *apiclient.ServerContext, projects map[string]string, limit int, now time.Time) error {
	dbs, err := rt.databases.ListDesiredDatabases(r.Context())
	if err != nil {
		return fmt.Errorf("list databases: %w", err)
	}
	canSee, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return fmt.Errorf("database visibility: %w", err)
	}
	visible := dbs[:0:0]
	for _, d := range dbs {
		if canSee(d.Name) {
			visible = append(visible, d)
		}
	}
	// Capped before the per database backup lookups.
	for _, d := range capSection(out, "databases", visible, limit) {
		item := apiclient.ServerContextDatabase{Name: serverContextText(d.Name), Engine: d.Engine, Project: projects[d.ProjectID]}
		item.Backup, item.BackupAgeHours = rt.serverContextBackup(r.Context(), d.Name, now)
		out.Databases = append(out.Databases, item)
	}
	return nil
}

func (rt *Router) serverContextBackup(ctx context.Context, database string, now time.Time) (string, int) {
	if rt.backupHistory == nil {
		return "unknown", 0
	}
	history, err := rt.backupHistory.ListBackupHistory(ctx, database, serverContextBackupLookback, nil)
	if err != nil {
		return "unknown", 0
	}
	for _, h := range history {
		if h.Status != store.BackupStatusSucceeded {
			continue
		}
		at, ok := parseSummaryTime(h.FinishedAt)
		if !ok {
			return "unknown", 0
		}
		return "ok", int(now.Sub(at).Hours())
	}
	return "none_recent", 0
}

func (rt *Router) serverContextFreezes(r *http.Request, out *apiclient.ServerContext, canSeeApp func(string) bool, limit int, now time.Time) error {
	_, limited, err := rt.callerAppVisibility(r)
	if err != nil {
		return fmt.Errorf("resolve caller visibility: %w", err)
	}
	if err := rt.serverContextMaintenanceFreezes(r, out, canSeeApp, limited, now); err != nil {
		return err
	}
	s, ok := rt.deploySafety.(deployFreezeStore)
	if !ok {
		out.Unavailable = append(out.Unavailable, "freezes")
		return nil
	}
	freezes, err := s.ListDeployFreezes(r.Context())
	if err != nil {
		return fmt.Errorf("list deploy freezes: %w", err)
	}
	for _, f := range freezes {
		if !f.Enabled || (limited && !serverContextFreezeInScope(f, canSeeApp)) {
			continue
		}
		item := apiclient.ServerContextFreeze{Name: serverContextText(f.Name), Scope: f.Scope}
		if active, until := deploy.FreezeActiveAt(f, now); active {
			item.Active, item.Until = true, until.UTC().Format(time.RFC3339)
		}
		out.Freezes = append(out.Freezes, item)
	}
	out.Freezes = capSection(out, "freezes", out.Freezes, limit)
	return nil
}

// serverContextMaintenanceFreezes adds the maintenance windows that refuse deploys. Team tenants
// and limited callers follow the schedule overview and deploy freeze rules, whichever is stricter.
func (rt *Router) serverContextMaintenanceFreezes(r *http.Request, out *apiclient.ServerContext, canSeeApp func(string) bool, limited bool, now time.Time) error {
	if rt.scheduledMaintenance == nil {
		return nil
	}
	principalType, principalID, _, err := rt.callerPrincipal(r)
	if err != nil {
		return fmt.Errorf("maintenance caller: %w", err)
	}
	teams, err := rt.principalTeamScope(r.Context(), principalType, principalID)
	if err != nil {
		return fmt.Errorf("maintenance team scope: %w", err)
	}
	tenant := teams != nil && !teams.instance
	windows, err := rt.scheduledMaintenance.ListMaintenanceWindows(r.Context(), now)
	if err != nil {
		return fmt.Errorf("list maintenance windows: %w", err)
	}
	for _, w := range windows {
		scope, visible := w.Scope, !tenant && !limited
		switch w.Scope {
		case store.MaintenanceScopeApp:
			scope, visible = store.FreezeScopeApps, (!tenant && !limited) || canSeeApp(w.Target)
		case store.MaintenanceScopeAll:
			visible = !tenant
		}
		if !w.Freeze || !visible {
			continue
		}
		item := apiclient.ServerContextFreeze{Name: serverContextText("maintenance: " + w.Title), Scope: scope}
		if !now.Before(w.StartsAt) && now.Before(w.EndsAt) {
			item.Active = true
			if !w.Ongoing {
				item.Until = w.EndsAt.UTC().Format(time.RFC3339)
			}
		}
		out.Freezes = append(out.Freezes, item)
	}
	return nil
}

// A limited caller gets a freeze only when it names their apps alone, or names nothing at all.
func serverContextFreezeInScope(f store.DeployFreeze, canSeeApp func(string) bool) bool {
	if f.Environment != "" {
		return false
	}
	return !slices.ContainsFunc(f.Apps, func(app string) bool { return !canSeeApp(app) })
}

func (rt *Router) serverContextIncidents(r *http.Request, out *apiclient.ServerContext, limit int) error {
	list, err := rt.incidents.ListInternalStatusIncidents(r.Context(), incidentListLimit)
	if err != nil {
		return fmt.Errorf("list incidents: %w", err)
	}
	sight, err := rt.incidentSight(r)
	if err != nil {
		return fmt.Errorf("incident visibility: %w", err)
	}
	for _, i := range list {
		if i.InternalState == store.IncidentStateResolved || !rt.incidentReadable(r, sight, i) {
			continue
		}
		out.Incident = append(out.Incident, apiclient.ServerContextIncident{Title: serverContextText(i.Title), State: i.InternalState, Impact: i.Impact})
	}
	out.Incident = capSection(out, "incidents", out.Incident, limit)
	return nil
}

// fitServerContext shortens the longest section until the encoded summary fits maxBytes.
func fitServerContext(out *apiclient.ServerContext, maxBytes int) error {
	for {
		raw, err := json.Marshal(out)
		if err != nil {
			return fmt.Errorf("encode server context: %w", err)
		}
		if len(raw) <= maxBytes {
			return nil
		}
		sizes := map[string]int{
			"projects": len(out.Projects), "apps": len(out.Apps), "databases": len(out.Databases), "domains": len(out.Domains),
			"servers": len(out.Servers), "problems": len(out.Problems), "freezes": len(out.Freezes), "incidents": len(out.Incident),
		}
		longest, n := "", 0
		for name, size := range sizes {
			if size > n || (size == n && size > 0 && name < longest) {
				longest, n = name, size
			}
		}
		if n == 0 {
			return nil
		}
		keep := n * 3 / 4
		switch longest {
		case "projects":
			out.Projects = capSection(out, longest, out.Projects, keep)
		case "apps":
			out.Apps = capSection(out, longest, out.Apps, keep)
		case "databases":
			out.Databases = capSection(out, longest, out.Databases, keep)
		case "domains":
			out.Domains = capSection(out, longest, out.Domains, keep)
		case "servers":
			out.Servers = capSection(out, longest, out.Servers, keep)
		case "problems":
			out.Problems = capSection(out, longest, out.Problems, keep)
		case "freezes":
			out.Freezes = capSection(out, longest, out.Freezes, keep)
		case "incidents":
			out.Incident = capSection(out, longest, out.Incident, keep)
		}
	}
}
