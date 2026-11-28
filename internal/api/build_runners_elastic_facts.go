package api

import (
	"context"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/buildrunners"
	"github.com/glincker/levelrail/internal/store"
)

// ElasticLabelKey and ElasticLabelValue tag a node as an elastic runner, next to the elastic row.
const (
	ElasticLabelKey   = "build_runner"
	ElasticLabelValue = "elastic"
)

const (
	elasticLabelKey   = ElasticLabelKey
	elasticLabelValue = ElasticLabelValue
	// hoursPerMonth is the billing convention listed monthly prices use.
	hoursPerMonth = 730.0
	// unknownSpendUSD stands in for spend that cannot be priced so the budget check fails closed.
	unknownSpendUSD = 1e12
)

// elasticFacts is one consistent read of the elastic rows and the nodes behind them.
type elasticFacts struct {
	rows    map[string]store.NodeProvision
	runners []buildrunners.Runner
	nodes   map[string]store.Node
	labels  map[string]map[string]string
	spend   float64
	// projected is what live runners will still cost to the end of the month.
	projected float64
	prices    map[string]float64
	// nodesKnown and labelsKnown are false when the read failed, so absence proves nothing.
	nodesKnown  bool
	labelsKnown bool
}

// elasticRowSource is the default ElasticRunnerSource: it reads the real provision rows.
// The three preview calls share one read so a provider price list is fetched once.
type elasticRowSource struct {
	rt    *Router
	mu    sync.Mutex
	at    time.Time
	facts elasticFacts
}

// elasticFactsShare bounds how long the three calls of one preview reuse a read.
const elasticFactsShare = 3 * time.Second

func (s *elasticRowSource) read(ctx context.Context) elasticFacts {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Since(s.at) > elasticFactsShare {
		s.facts, s.at = s.rt.gatherElasticFacts(ctx, time.Now()), time.Now()
	}
	return s.facts
}

// ElasticRunners lists the elastic rows as planner runners.
func (s *elasticRowSource) ElasticRunners(ctx context.Context) []buildrunners.Runner {
	return s.read(ctx).runners
}

// ElasticSpendMonthUSD is the projected month cost: spend so far plus what live runners still cost.
func (s *elasticRowSource) ElasticSpendMonthUSD(ctx context.Context) float64 {
	f := s.read(ctx)
	return f.spend + f.projected
}

// ElasticPrices maps each allowed size to its listed monthly USD price.
func (s *elasticRowSource) ElasticPrices(ctx context.Context) map[string]float64 {
	return s.read(ctx).prices
}

func (rt *Router) elasticRunnerSource() ElasticRunnerSource {
	if rt.elasticRunners != nil {
		return rt.elasticRunners
	}
	rt.elasticRowsOnce.Do(func() { rt.elasticRows = &elasticRowSource{rt: rt} })
	return rt.elasticRows
}

// elasticListedPrices reads the account's price list for the sizes the settings allow; an unlisted size stays absent so it refuses.
func (rt *Router) elasticListedPrices(ctx context.Context) map[string]float64 {
	out := map[string]float64{}
	caps, _ := rt.elasticCaps(ctx)
	if caps.AccountID == "" || len(caps.AllowedRegions) == 0 {
		return out
	}
	provisioner, _, ok := rt.elasticProvisioner(ctx, caps.AccountID)
	if !ok {
		return out
	}
	sizes, err := provisioner.ListSizes(ctx, caps.AllowedRegions[0])
	if err != nil {
		return out
	}
	rate := rt.eurToUSD(ctx)
	for _, size := range caps.SizeByArch {
		if usd, known := listedMonthlyUSD(sizes, size, rate); known {
			out[size] = usd
		}
	}
	return out
}

// elasticProvisioner resolves the one account's provisioner and its provider name.
func (rt *Router) elasticProvisioner(ctx context.Context, accountID string) (NodeProvisioner, string, bool) {
	st, has := rt.cloudAcctStore()
	if !has || accountID == "" {
		return nil, "", false
	}
	acct, err := st.GetCloudAccount(ctx, accountID)
	if err != nil {
		return nil, "", false
	}
	p, ok, _, _ := rt.resolveNodeProvisionerForAccount(ctx, acct.Provider, accountID)
	return p, acct.Provider, ok
}

// gatherElasticFacts reads rows, nodes, builds and the listed prices in one pass.
func (rt *Router) gatherElasticFacts(ctx context.Context, now time.Time) elasticFacts {
	if rt.nodeProvisions == nil {
		return emptyElasticFacts()
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		return emptyElasticFacts()
	}
	return rt.elasticFactsFromRows(ctx, now, rows, true)
}

func emptyElasticFacts() elasticFacts {
	return elasticFacts{prices: map[string]float64{}, rows: map[string]store.NodeProvision{}, runners: []buildrunners.Runner{}, nodes: map[string]store.Node{}, labels: map[string]map[string]string{}}
}

// elasticFactsFromRows builds the facts from rows already read; withPrices false skips the provider price list, which a module-off teardown does not need.
func (rt *Router) elasticFactsFromRows(ctx context.Context, now time.Time, rows []store.NodeProvision, withPrices bool) elasticFacts {
	f := emptyElasticFacts()
	if rt.nodes != nil {
		if list, err := rt.nodes.ListNodes(ctx); err == nil {
			f.nodesKnown = true
			for _, n := range list {
				f.nodes[n.ID] = n
			}
		}
	}
	if rt.multiNode != nil {
		if l, err := rt.multiNode.store.ListNodeLabels(ctx); err == nil {
			f.labels, f.labelsKnown = l, true
		}
	}
	infos := map[string]struct {
		used, waiting int
		last          time.Time
	}{}
	haveInfo := false
	if rt.buildRunnerNodes != nil {
		if list, err := rt.buildRunnerNodes(ctx); err == nil {
			haveInfo = true
			for _, n := range list {
				infos[n.ID] = struct {
					used, waiting int
					last          time.Time
				}{n.SlotsUsed, n.Waiting, n.LastBuildAt}
			}
		}
	}
	if withPrices {
		f.prices = rt.elasticListedPrices(ctx)
	}
	for _, p := range rows {
		if !p.Elastic {
			continue
		}
		f.rows[p.ID] = p
		f.spend += elasticRowSpend(p, f.prices, now)
		if !provisionCountsAgainstCap(p) {
			continue
		}
		f.projected += elasticRowRemaining(p, f.prices, now)
		r := buildrunners.Runner{ID: p.ID, Arch: p.Arch, Elastic: true, MonthlyUSD: f.prices[p.Size]}
		if p.Status == store.NodeProvisionStatusDestroying {
			r.Cordoned = true
		}
		if p.Status == store.NodeProvisionStatusReady && p.NodeID != "" {
			n, nodeKnown := f.nodes[p.NodeID]
			info := infos[p.NodeID]
			r.Cordoned = nodeKnown && !n.Schedulable
			r.ActiveBuilds = info.used + info.waiting
			// Without build facts a runner is assumed busy, so it is never destroyed blind.
			if !haveInfo {
				r.ActiveBuilds = 1
			}
			if nodeKnown {
				r.IdleSince = p.UpdatedAt
				if info.last.After(r.IdleSince) {
					r.IdleSince = info.last
				}
			}
		}
		f.runners = append(f.runners, r)
	}
	return f
}

// elasticRowSpend prices one row for the current month by hours alive; an unpriced size fails closed.
func elasticRowSpend(p store.NodeProvision, prices map[string]float64, now time.Time) float64 {
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
	start := p.CreatedAt
	if start.Before(monthStart) {
		start = monthStart
	}
	end := now
	if !provisionCountsAgainstCap(p) {
		end = p.UpdatedAt
	}
	if !end.After(start) {
		return 0
	}
	price, ok := prices[p.Size]
	if !ok {
		return unknownSpendUSD
	}
	return price * end.Sub(start).Hours() / hoursPerMonth
}

// elasticRowRemaining prices what a live row will still cost until the month ends; an unpriced size fails closed.
func elasticRowRemaining(p store.NodeProvision, prices map[string]float64, now time.Time) float64 {
	monthEnd := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, now.Location())
	price, ok := prices[p.Size]
	if !ok {
		return unknownSpendUSD
	}
	return price * monthEnd.Sub(now).Hours() / hoursPerMonth
}
