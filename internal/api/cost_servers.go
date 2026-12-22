package api

import (
	"context"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/usagecost"
)

// costServerShares shares each node's bill out per app. A server Levelrail
// created uses the provider's price, then the usage cost nodes, then the
// advisor's advisor.node_prices; with none it stays unpriced, never guessed.
func (rt *Router) costServerShares(ctx context.Context, rows []usagecost.DailyCost, nodes map[string]usagecost.NodePrice, s usagecost.Settings, now time.Time) []usagecost.ServerShare {
	merged := make(map[string]usagecost.NodePrice, len(nodes))
	for id, n := range nodes {
		merged[rt.advisorNodeOf(id)] = n
	}
	if rt.runtimeSettings != nil {
		prices, _ := runtimesettings.ParseNodePrices(rt.runtimeSettings.String(ctx, runtimesettings.KeyAdvisorNodePrices))
		for id, price := range prices {
			if n, ok := merged[id]; ok && n.Priced() {
				continue
			}
			n := merged[id]
			n.NodeID, n.MonthlyPrice = id, price
			merged[id] = rt.withNodeCapacity(ctx, n, now)
		}
	}
	created := rt.createdServerPrices(ctx, merged, s.Currency, now)
	norm := make([]usagecost.DailyCost, len(rows))
	for i, r := range rows {
		r.NodeID = rt.advisorNodeOf(r.NodeID)
		norm[i] = r
	}
	savings := map[string]float64{}
	for _, f := range rt.advisorFindingsCached() {
		if f.Impact.MonthlySaving != nil {
			savings[f.Resource.String()] += *f.Impact.MonthlySaving
		}
	}
	return usagecost.ServerShares(usagecost.ServerSharesInput{Rows: norm, Nodes: merged, Settings: s, Savings: savings, Created: created})
}

// createdServerPrices writes the provider price of each held server into prices
// and describes those servers. A price in another currency is only reported.
func (rt *Router) createdServerPrices(ctx context.Context, prices map[string]usagecost.NodePrice, currency string, now time.Time) map[string]usagecost.ServerMeta {
	if rt.nodeProvisions == nil {
		return nil
	}
	rows, err := rt.nodeProvisions.ListNodeProvisions(ctx)
	if err != nil {
		rt.logger.Warn("api: cost servers: list provisions failed", "error", err.Error())
		return nil
	}
	if currency == "" {
		currency = usagecost.DefaultSettings().Currency
	}
	out := map[string]usagecost.ServerMeta{}
	for _, p := range rows {
		if p.NodeID == "" || !spendHeld(p) {
			continue
		}
		meta := usagecost.ServerMeta{Provider: p.Provider, Region: p.Region}
		if p.PriceMonthlyMicros > 0 && p.PriceCurrency != "" {
			price := float64(p.PriceMonthlyMicros) / 1e6
			if strings.EqualFold(p.PriceCurrency, currency) {
				n := prices[p.NodeID]
				n.NodeID, n.MonthlyPrice = p.NodeID, price
				prices[p.NodeID] = rt.withNodeCapacity(ctx, n, now)
				meta.FromProvider = true
			} else {
				meta.ListPrice, meta.ListCurrency = &price, strings.ToUpper(p.PriceCurrency)
			}
		}
		out[p.NodeID] = meta
	}
	return out
}

// withNodeCapacity fills the detected capacity the shares are weighed against.
func (rt *Router) withNodeCapacity(ctx context.Context, n usagecost.NodePrice, now time.Time) usagecost.NodePrice {
	if n.VCPUs > 0 && n.MemoryGiB > 0 {
		return n
	}
	v, m := rt.usageNodeCapacity(ctx, n.NodeID, now)
	if n.VCPUs <= 0 {
		n.VCPUs = v
	}
	if n.MemoryGiB <= 0 {
		n.MemoryGiB = m
	}
	return n
}
