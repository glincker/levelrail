package api

import (
	"context"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/usagecost"
)

type costProvisions struct {
	NodeProvisionStore
	rows []store.NodeProvision
}

func (c costProvisions) ListNodeProvisions(context.Context) ([]store.NodeProvision, error) {
	return c.rows, nil
}

func TestCostServerSharesProviderPrices(t *testing.T) {
	f := newUsageFixture(t)
	row := func(node, currency string, micros int64) store.NodeProvision {
		return store.NodeProvision{
			ID: node, NodeID: node, Provider: "hetzner", Status: store.NodeProvisionStatusReady,
			PriceMonthlyMicros: micros, PriceCurrency: currency,
		}
	}
	gone := row("gone", "USD", 5_000_000)
	gone.ReleasedAt = time.Now()
	f.rt.nodeProvisions = costProvisions{rows: []store.NodeProvision{
		row("cloud", "USD", 7_000_000), row("listed", "USD", 3_000_000), row("euro", "EUR", 4_000_000), row("unknown", "", 0), gone,
	}}
	manual := map[string]usagecost.NodePrice{"cloud": {MonthlyPrice: 99}}
	got := map[string]usagecost.ServerShare{}
	for _, s := range f.rt.costServerShares(context.Background(), nil, manual, usagecost.DefaultSettings(), time.Now()) {
		got[s.NodeID] = s
	}
	if len(got) != 4 {
		t.Fatalf("servers = %v", got)
	}
	if c := got["cloud"]; c.MonthlyPrice == nil || *c.MonthlyPrice != 99 || c.PriceSource != usagecost.PriceSourceManual {
		t.Fatalf("operator price must win over provider: %+v", c)
	}
	if l := got["listed"]; l.MonthlyPrice == nil || *l.MonthlyPrice != 3 || l.PriceSource != usagecost.PriceSourceProvider {
		t.Fatalf("provider price fills a missing one: %+v", l)
	}
	if e := got["euro"]; e.MonthlyPrice != nil || e.ListPrice == nil || *e.ListPrice != 4 || e.ListCurrency != "EUR" {
		t.Fatalf("other currency must not be mixed: %+v", e)
	}
	if u := got["unknown"]; u.MonthlyPrice != nil || u.ListPrice != nil || u.Provider != "hetzner" {
		t.Fatalf("unknown must stay unknown: %+v", u)
	}
}
