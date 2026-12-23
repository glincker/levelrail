package api

import (
	"cmp"
	"context"
	"log/slog"
	"math"
	"net/http"
	"slices"
	"time"

	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/placement"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/usagecost"
)

const (
	envFleetChangeWindow = "APP_FLEET_SUMMARY_CHANGE_WINDOW"
	envFleetMaxChanges   = "APP_FLEET_SUMMARY_MAX_CHANGES"

	fleetDefaultChangeWindow = 7 * 24 * time.Hour
	fleetDefaultMaxChanges   = 20

	fleetKindApp      = "app"
	fleetKindDatabase = "database"

	fleetRiskServerOffline = "server_offline"
	fleetRiskUnhealthy     = "unhealthy"
	fleetRiskNotBackedUp   = "not_backed_up"
	fleetRiskBackupFailing = "backup_failing"
)

type fleetWorkloads struct {
	Apps      int `json:"apps"`
	Databases int `json:"databases"`
	Healthy   int `json:"healthy"`
	Unhealthy int `json:"unhealthy"`
	// Other covers starting, sleeping, stopped and not yet deployed.
	Other int `json:"other"`
}

type fleetProject struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Apps      int    `json:"apps"`
	Databases int    `json:"databases"`
	Unhealthy int    `json:"unhealthy"`
}

type fleetServer struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Cloud  string `json:"cloud,omitempty"`
	Region string `json:"region,omitempty"`
	Online bool   `json:"online"`
	// MonthlyCost is null when nobody has set a price, never 0.
	MonthlyCost *float64 `json:"monthly_cost"`
}

type fleetGroup struct {
	Name    string `json:"name"`
	Servers int    `json:"servers"`
}

type fleetCost struct {
	// Amount sums the priced servers only and is null when none has a price.
	Amount          *float64 `json:"amount"`
	Currency        string   `json:"currency"`
	PricedServers   int      `json:"priced_servers"`
	UnpricedServers int      `json:"unpriced_servers"`
}

type fleetRisk struct {
	Kind         string `json:"kind"`
	ResourceKind string `json:"resource_kind"`
	Resource     string `json:"resource"`
	ServerID     string `json:"server_id,omitempty"`
}

type fleetChange struct {
	Kind         string    `json:"kind"`
	ResourceKind string    `json:"resource_kind"`
	Resource     string    `json:"resource"`
	Status       string    `json:"status"`
	At           time.Time `json:"at"`
}

// fleetSummaryResource has empty servers, clouds, regions and null cost when ServersVisible is false.
type fleetSummaryResource struct {
	GeneratedAt time.Time      `json:"generated_at"`
	Workloads   fleetWorkloads `json:"workloads"`
	Projects    []fleetProject `json:"projects"`
	// ServersVisible tells "no servers" apart from "you may not read them".
	ServersVisible bool          `json:"servers_visible"`
	Servers        []fleetServer `json:"servers"`
	Clouds         []fleetGroup  `json:"clouds"`
	Regions        []fleetGroup  `json:"regions"`
	MonthlyCost    *fleetCost    `json:"monthly_cost"`
	Risks          []fleetRisk   `json:"risks"`
	Changes        []fleetChange `json:"changes"`
}

// handleFleetSummary handles GET /api/v1/fleet/summary. The payload carries no addresses, env names or images.
func (rt *Router) handleFleetSummary(w http.ResponseWriter, r *http.Request) {
	// ref: 5224537ed276
	ctx := r.Context()
	out := fleetSummaryResource{GeneratedAt: time.Now().UTC(), Projects: []fleetProject{}, Risks: []fleetRisk{}, Changes: []fleetChange{}}
	services, err := rt.fleetWorkloadSummary(r, &out)
	if err != nil {
		rt.internalError(w, "api: fleet summary: workloads", err)
		return
	}
	seesServers := requestTeamScope(r) == nil && rt.callerHasAbility(r, AbilityRoot)
	out.ServersVisible = seesServers
	if seesServers {
		if err := rt.fleetServerSummary(ctx, &out); err != nil {
			rt.internalError(w, "api: fleet summary: servers", err)
			return
		}
	}
	if rt.backupProtection != nil {
		rows, _, _, err := rt.callerCoverage(r)
		if err != nil {
			rt.internalError(w, "api: fleet summary: backup coverage", err)
			return
		}
		out.Risks = append(out.Risks, fleetBackupRisks(rows)...)
	}
	rt.fleetChanges(r, services, seesServers, &out)
	writeJSON(w, http.StatusOK, out)
}

// fleetWorkloadSummary counts what the caller can read and returns the visible app names.
func (rt *Router) fleetWorkloadSummary(r *http.Request, out *fleetSummaryResource) ([]string, error) {
	ctx := r.Context()
	canSeeApp, err := rt.appVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	canSeeDB, err := rt.databaseVisibilityFilter(r)
	if err != nil {
		return nil, err
	}
	services, err := rt.apps.ListDesiredServices(ctx)
	if err != nil {
		return nil, err
	}
	databases, err := rt.databases.ListDesiredDatabases(ctx)
	if err != nil {
		return nil, err
	}
	type workload struct{ kind, name, project, controller string }
	var items []workload
	var apps []string
	for _, s := range services {
		if canSeeApp(s.Name) {
			apps = append(apps, s.Name)
			items = append(items, workload{fleetKindApp, s.Name, s.ProjectID, applicationControllerName(s.Name)})
		}
	}
	for _, d := range databases {
		if canSeeDB(d.Name) {
			items = append(items, workload{fleetKindDatabase, d.Name, d.ProjectID, databaseControllerName(d.Name)})
		}
	}
	controllers := make([]string, len(items))
	for i, it := range items {
		controllers[i] = it.controller
	}
	conditions, err := rt.deploys.GetConditionsForControllers(ctx, controllers)
	if err != nil {
		return nil, err
	}
	sleeping, err := rt.sleepingApps(ctx)
	if err != nil {
		return nil, err
	}
	projects := map[string]*fleetProject{}
	for _, it := range items {
		status := summarizeAppConditions(conditions[it.controller])
		if it.kind == fleetKindApp {
			status = withSleepStatus(status, sleeping[it.name])
		}
		var p *fleetProject
		if it.project != "" {
			if p = projects[it.project]; p == nil {
				p = &fleetProject{ID: it.project, Name: it.project}
				projects[it.project] = p
			}
		}
		if it.kind == fleetKindApp {
			out.Workloads.Apps++
			if p != nil {
				p.Apps++
			}
		} else {
			out.Workloads.Databases++
			if p != nil {
				p.Databases++
			}
		}
		switch status.Variant {
		case "success":
			out.Workloads.Healthy++
		case "destructive":
			out.Workloads.Unhealthy++
			out.Risks = append(out.Risks, fleetRisk{Kind: fleetRiskUnhealthy, ResourceKind: it.kind, Resource: it.name})
			if p != nil {
				p.Unhealthy++
			}
		default:
			out.Workloads.Other++
		}
	}
	if len(projects) > 0 && rt.projects != nil {
		all, err := rt.projects.ListProjects(ctx)
		if err != nil {
			return nil, err
		}
		for _, p := range all {
			if f := projects[p.ID]; f != nil {
				f.Name = p.Name
			}
		}
	}
	for _, p := range projects {
		out.Projects = append(out.Projects, *p)
	}
	slices.SortFunc(out.Projects, func(a, b fleetProject) int { return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID)) })
	return apps, nil
}

func (rt *Router) fleetServerSummary(ctx context.Context, out *fleetSummaryResource) error {
	var nodes []store.Node
	if rt.nodes != nil {
		var err error
		if nodes, err = rt.nodes.ListNodes(ctx); err != nil {
			return err
		}
	}
	// The control plane's own server has no node row on every install.
	if !slices.ContainsFunc(nodes, func(n store.Node) bool { return rt.isLocalNodeRecord(&n) }) {
		nodes = append(nodes, store.Node{ID: rt.localNodeID, Name: "local", Status: store.NodeStatusOnline})
	}
	prices, currency, err := rt.fleetPrices(ctx)
	if err != nil {
		return err
	}
	cost := &fleetCost{Currency: currency}
	clouds, regions := map[string]int{}, map[string]int{}
	total := 0.0
	out.Servers = []fleetServer{}
	for _, n := range nodes {
		if n.Role == store.NodeRoleClusterAgent {
			continue
		}
		s := fleetServer{ID: n.ID, Name: n.Name, Cloud: n.Provider, Region: n.Region,
			Online: n.Status == store.NodeStatusOnline || n.Status == store.NodeStatusCordoned}
		if price, ok := prices[rt.advisorNodeOf(n.ID)]; ok {
			s.MonthlyCost = &price
			total += price
			cost.PricedServers++
		} else {
			cost.UnpricedServers++
		}
		if n.Status == store.NodeStatusOffline {
			out.Risks = append(out.Risks, fleetRisk{Kind: fleetRiskServerOffline, ResourceKind: "server", Resource: n.Name, ServerID: n.ID})
		}
		if n.Provider != "" {
			clouds[n.Provider]++
		}
		if n.Region != "" {
			regions[n.Region]++
		}
		out.Servers = append(out.Servers, s)
	}
	if cost.PricedServers > 0 {
		total = math.Round(total*100) / 100
		cost.Amount = &total
	}
	out.MonthlyCost, out.Clouds, out.Regions = cost, fleetGroups(clouds), fleetGroups(regions)

	cands, err := rt.placementCandidates(ctx)
	if err != nil {
		return err
	}
	inputs, err := rt.riskInputs(ctx)
	if err != nil {
		return err
	}
	for _, d := range placement.DomainRisks(cands, inputs) {
		out.Risks = append(out.Risks, fleetRisk{Kind: d.Kind, ResourceKind: fleetKindApp, Resource: d.Name, ServerID: d.NodeID})
	}
	return nil
}

// fleetPrices returns the known monthly bill per server, the usage cost price winning over the advisor's.
func (rt *Router) fleetPrices(ctx context.Context) (map[string]float64, string, error) {
	prices := map[string]float64{}
	currency := usagecost.DefaultSettings().Currency
	if rt.runtimeSettings != nil {
		advisor, _ := runtimesettings.ParseNodePrices(rt.runtimeSettings.String(ctx, runtimesettings.KeyAdvisorNodePrices))
		for id, price := range advisor {
			if price > 0 {
				prices[rt.advisorNodeOf(id)] = price
			}
		}
	}
	st := rt.usageStore()
	if st == nil {
		return prices, currency, nil
	}
	settings, err := st.GetUsageCostSettings(ctx)
	if err != nil {
		return nil, "", err
	}
	configured, err := st.ListUsageCostNodes(ctx)
	if err != nil {
		return nil, "", err
	}
	for id, n := range configured {
		if n.MonthlyPrice > 0 {
			prices[rt.advisorNodeOf(id)] = n.MonthlyPrice
		}
	}
	return prices, cmp.Or(settings.Currency, currency), nil
}

func fleetGroups(counts map[string]int) []fleetGroup {
	out := make([]fleetGroup, 0, len(counts))
	for name, n := range counts {
		out = append(out, fleetGroup{Name: name, Servers: n})
	}
	slices.SortFunc(out, func(a, b fleetGroup) int { return cmp.Compare(a.Name, b.Name) })
	return out
}

func fleetBackupRisks(rows []backup.CoverageRow) []fleetRisk {
	var out []fleetRisk
	for _, row := range rows {
		if row.Scratch {
			continue
		}
		risk := fleetRisk{ResourceKind: fleetKindDatabase, Resource: row.Name}
		if row.Kind != store.BackupResourceKindDatabase {
			risk.ResourceKind, risk.Resource = fleetKindApp, row.AppName
		}
		switch row.State {
		case backup.CoverageUnprotected:
			risk.Kind = fleetRiskNotBackedUp
		case backup.CoverageFailing:
			risk.Kind = fleetRiskBackupFailing
		default:
			continue
		}
		// An app with several volumes is one risk per kind.
		if !slices.Contains(out, risk) {
			out = append(out, risk)
		}
	}
	return out
}

// fleetChanges lists recent deploys of visible apps, plus server moves for callers who may read servers.
func (rt *Router) fleetChanges(r *http.Request, apps []string, seesServers bool, out *fleetSummaryResource) {
	ctx := r.Context()
	since := out.GeneratedAt.Add(-envDuration(envFleetChangeWindow, fleetDefaultChangeWindow))
	if src, ok := rt.deployAttempts.(successfulDeploySource); ok && len(apps) > 0 {
		deploys, err := src.LatestSuccessfulDeploys(ctx, apps)
		if err != nil {
			rt.logger.Warn("api: fleet summary: deploys unavailable", slog.String("error", err.Error()))
		}
		for name, at := range deploys {
			if at.After(since) {
				out.Changes = append(out.Changes, fleetChange{Kind: "deploy", ResourceKind: fleetKindApp, Resource: name, Status: "succeeded", At: at.UTC()})
			}
		}
	}
	limit := envInt(envFleetMaxChanges, fleetDefaultMaxChanges)
	if seesServers && rt.multiNode != nil {
		moves, err := rt.multiNode.store.ListNodeMoves(ctx, store.NodeMoveFilter{Limit: limit})
		if err != nil {
			rt.logger.Warn("api: fleet summary: moves unavailable", slog.String("error", err.Error()))
		}
		for _, m := range moves {
			at, err := time.Parse(time.RFC3339Nano, m.StartedAt)
			if err != nil || !at.After(since) {
				continue
			}
			out.Changes = append(out.Changes, fleetChange{Kind: "move", ResourceKind: m.Kind, Resource: m.Resource, Status: m.Status, At: at.UTC()})
		}
	}
	slices.SortFunc(out.Changes, func(a, b fleetChange) int { return cmp.Or(b.At.Compare(a.At), cmp.Compare(a.Resource, b.Resource)) })
	out.Changes = out.Changes[:min(len(out.Changes), limit)]
}
