package api

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/buildrunners"
)

// ElasticDemandSource lists the builds that currently want a new runner. A later slice fills it.
type ElasticDemandSource interface {
	ElasticDemands(ctx context.Context) []buildrunners.Demand
}

// ElasticDemandClearer is optional: a source that implements it drops the demands for an arch once a runner for it was created.
type ElasticDemandClearer interface {
	ClearElasticDemand(arch string)
}

// ElasticRunnerSource lists the elastic runners and what they cost so far. The control plane fills it with the real elastic rows unless a test or caller sets another.
type ElasticRunnerSource interface {
	ElasticRunners(ctx context.Context) []buildrunners.Runner
	ElasticSpendMonthUSD(ctx context.Context) float64
	ElasticPrices(ctx context.Context) map[string]float64
}

// SetElasticRunnerSources wires the demand and runner facts behind the elastic preview.
func (rt *Router) SetElasticRunnerSources(d ElasticDemandSource, r ElasticRunnerSource) {
	rt.elasticDemand, rt.elasticRunners = d, r
}

type elasticSettingsView struct {
	DryRun                    bool     `json:"dry_run"`
	MaxRunners                int      `json:"max_runners"`
	MaxMonthlyUSD             int      `json:"max_monthly_usd"`
	IdleTTLSeconds            int      `json:"idle_ttl_seconds"`
	MaxWaitSeconds            int      `json:"max_wait_seconds"`
	QueueWaitThresholdSeconds int      `json:"queue_wait_threshold_seconds"`
	AllowedRegions            []string `json:"allowed_regions"`
	AllowedSizes              []string `json:"allowed_sizes"`
	AccountID                 string   `json:"account_id"`
}

type elasticPreviewResponse struct {
	Enabled    bool                     `json:"enabled"`
	Settings   elasticSettingsView      `json:"settings"`
	Demands    []buildrunners.Demand    `json:"demands"`
	Runners    []buildrunners.Runner    `json:"runners"`
	Provisions []buildrunners.Provision `json:"provisions"`
	Destroys   []buildrunners.Destroy   `json:"destroys"`
	Refusals   []buildrunners.Refusal   `json:"refusals"`
	// Events are the worker's latest decisions, such as would_provision and would_destroy in dry run.
	Events []elasticEvent `json:"events"`
}

// elasticCaps reads the live settings; a bad size entry leaves that arch unmapped so it refuses.
func (rt *Router) elasticCaps(ctx context.Context) (buildrunners.Caps, elasticSettingsView) {
	rs := rt.RuntimeSettings()
	view := elasticSettingsView{AllowedRegions: []string{}, AllowedSizes: []string{}}
	if rs == nil {
		return buildrunners.Caps{}, view
	}
	view.DryRun = rs.Bool(ctx, KeyElasticRunnersDryRun)
	view.MaxRunners = rs.Int(ctx, KeyElasticRunnersMax)
	view.MaxMonthlyUSD = rs.Int(ctx, KeyElasticRunnersMaxUSD)
	view.IdleTTLSeconds = rs.Int(ctx, KeyElasticRunnersIdleTTL)
	view.MaxWaitSeconds = rs.Int(ctx, KeyElasticRunnersMaxWait)
	view.QueueWaitThresholdSeconds = rs.Int(ctx, KeyElasticRunnersQueueWait)
	view.AllowedRegions = nonNilStrings(rs.List(ctx, KeyElasticRunnersRegions))
	view.AllowedSizes = nonNilStrings(rs.List(ctx, KeyElasticRunnersSizes))
	view.AccountID = strings.TrimSpace(rs.String(ctx, KeyElasticRunnersAccountID))
	sizes := map[string]string{}
	for _, item := range view.AllowedSizes {
		if m, err := buildrunners.ParseSizeMap([]string{item}); err == nil {
			for k, v := range m {
				sizes[k] = v
			}
		}
	}
	return buildrunners.Caps{
		AccountID: view.AccountID, MaxRunners: view.MaxRunners, MaxMonthlyUSD: float64(view.MaxMonthlyUSD),
		IdleTTL:        time.Duration(view.IdleTTLSeconds) * time.Second,
		AllowedRegions: view.AllowedRegions, SizeByArch: sizes,
	}, view
}

// handleElasticRunnersPreview handles GET /api/v1/builds/runners/elastic/preview. It plans and never acts.
func (rt *Router) handleElasticRunnersPreview(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	caps, view := rt.elasticCaps(ctx)
	demands := []buildrunners.Demand{}
	runners := []buildrunners.Runner{}
	if rt.elasticDemand != nil {
		demands = append(demands, rt.elasticDemand.ElasticDemands(ctx)...)
	}
	src := rt.elasticRunnerSource()
	runners = append(runners, src.ElasticRunners(ctx)...)
	caps.SpentMonthUSD = src.ElasticSpendMonthUSD(ctx)
	caps.PriceBySize = src.ElasticPrices(ctx)
	enabled := false
	if rs := rt.RuntimeSettings(); rs != nil {
		enabled = rs.Bool(ctx, KeyElasticRunnersEnabled)
	}
	plan := buildrunners.Decide(demands, runners, caps, time.Now())
	writeJSON(w, http.StatusOK, elasticPreviewResponse{
		Enabled: enabled, Settings: view, Demands: demands, Runners: runners,
		Provisions: plan.Provisions, Destroys: plan.Destroys, Refusals: plan.Refusals, Events: rt.elasticBuildWorker().recent(),
	})
}
