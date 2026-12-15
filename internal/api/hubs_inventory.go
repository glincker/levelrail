package api

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/glincker/levelrail/internal/awshub"
	"github.com/glincker/levelrail/internal/cloudflarehub"
	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/hetznerhub"
	"github.com/glincker/levelrail/internal/hubs"
	"github.com/glincker/levelrail/internal/store"
)

const hubInventoryPageDefault = 100

type hubInventoryError struct {
	Hub   string `json:"hub"`
	Error string `json:"error"`
}

type hubInventorySummary struct {
	ByHub       map[string]int `json:"by_hub"`
	ByKind      map[string]int `json:"by_kind"`
	MonthlyCost *float64       `json:"monthly_cost,omitempty"`
}

type hubInventoryResponse struct {
	Items   []hubs.InventoryRow `json:"items"`
	Total   int                 `json:"total"`
	Summary hubInventorySummary `json:"summary"`
	Errors  []hubInventoryError `json:"errors"`
}

type hubInventoryEntry struct {
	rows []hubs.InventoryRow
	at   time.Time
}

// hubInventoryCache keeps each hub's last rows for the hub's own TTL, so this view adds no provider calls.
type hubInventoryCache struct {
	mu sync.Mutex
	m  map[string]hubInventoryEntry
}

var hubInventoryCaches sync.Map

func (rt *Router) hubInventoryCache() *hubInventoryCache {
	// ref: 7e9b8ce813d6
	v, _ := hubInventoryCaches.LoadOrStore(rt, &hubInventoryCache{m: map[string]hubInventoryEntry{}})
	return v.(*hubInventoryCache)
}

// hubRows returns the hub's rows from the cache while fresh, else reads them through the hub.
func (rt *Router) hubRows(ctx context.Context, id string, ni hubs.NormalizedInventory) ([]hubs.InventoryRow, error) {
	var ttl time.Duration
	if t, ok := ni.(hubs.InventoryTTL); ok {
		ttl = t.InventoryTTL(ctx)
	}
	c := rt.hubInventoryCache()
	c.mu.Lock()
	e, ok := c.m[id]
	c.mu.Unlock()
	if ok && ttl > 0 && time.Since(e.at) < ttl {
		return e.rows, nil
	}
	rows, err := ni.NormalizedInventory(ctx)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	c.m[id] = hubInventoryEntry{rows: rows, at: time.Now()}
	c.mu.Unlock()
	return rows, nil
}

func (rt *Router) handleHubsInventory(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := hubs.InventoryFilter{Hub: q.Get("hub"), Kind: q.Get("kind"), Region: q.Get("region"), Q: strings.TrimSpace(q.Get("q")), Unlinked: q.Get("unlinked") == "true"}
	var all []hubs.InventoryRow
	errs := []hubInventoryError{}
	for _, p := range rt.hubRegistry().List() {
		ni, ok := p.(hubs.NormalizedInventory)
		if !ok || (f.Hub != "" && f.Hub != p.ID()) {
			continue
		}
		rows, err := rt.hubRows(r.Context(), p.ID(), ni)
		switch {
		case errors.Is(err, hubs.ErrNotConnected):
		case err != nil:
			rt.logger.Warn("api: hubs inventory", slog.String("hub", p.ID()), slog.String("error", err.Error()))
			errs = append(errs, hubInventoryError{Hub: p.ID(), Error: "inventory could not be read"})
		default:
			all = append(all, rows...)
		}
	}
	rt.linkHubRows(r.Context(), all)
	items := make([]hubs.InventoryRow, 0, len(all))
	sum := hubInventorySummary{ByHub: map[string]int{}, ByKind: map[string]int{}}
	for _, row := range all {
		if !f.Match(row) {
			continue
		}
		items = append(items, row)
		sum.ByHub[row.Hub]++
		sum.ByKind[row.Kind]++
		if row.MonthlyCost != nil {
			c := *row.MonthlyCost
			if sum.MonthlyCost != nil {
				c += *sum.MonthlyCost
			}
			sum.MonthlyCost = &c
		}
	}
	hubs.SortRows(items)
	paged := pageQueryDefault(w, r, items, hubInventoryPageDefault)
	writeJSON(w, http.StatusOK, hubInventoryResponse{Items: append([]hubs.InventoryRow{}, paged...), Total: len(items), Summary: sum, Errors: errs})
}

// linkHubRows ties rows to registered nodes; a node read failure leaves rows unlinked, never failing the call.
func (rt *Router) linkHubRows(ctx context.Context, rows []hubs.InventoryRow) {
	if rt.nodes == nil || len(rows) == 0 {
		return
	}
	nodes, err := rt.nodes.ListNodes(ctx)
	if err != nil {
		return
	}
	addrs := make([]hubs.NodeAddr, 0, len(nodes))
	for _, n := range nodes {
		addrs = append(addrs, hubs.NodeAddr{ID: n.ID, Name: n.Name, Address: n.Address})
	}
	hubs.Link(rows, addrs)
}

func newHubInvRow(hub, kind, id, name, region, state string) hubs.InventoryRow {
	return hubs.InventoryRow{Hub: hub, Kind: kind, ID: id, Name: name, Region: region, State: state, Labels: map[string]string{}, URL: "/hubs/" + hub}
}

// InventoryTTL and NormalizedInventory: Hetzner.
func (s hetznerHubSource) InventoryTTL(ctx context.Context) time.Duration {
	return s.rt.hetznerTTL(ctx, "")
}

func (s hetznerHubSource) NormalizedInventory(ctx context.Context) ([]hubs.InventoryRow, error) {
	if s.rt.hetznerHub == nil {
		return nil, hubs.ErrNotConnected
	}
	var out []hubs.InventoryRow
	for _, m := range []struct{ src, kind string }{{hetznerhub.KindServers, hubs.KindServer}, {hetznerhub.KindFirewalls, hubs.KindFirewall}, {hetznerhub.KindVolumes, hubs.KindVolume}} {
		items, err := s.rt.hetznerHub.Inventory(ctx, m.src)
		if errors.Is(err, hetznerhub.ErrNotConnected) {
			return nil, hubs.ErrNotConnected
		}
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			row := newHubInvRow(hetznerHubID, m.kind, it.ID, it.Name, it.Location, it.Status)
			for k, v := range it.Labels {
				row.Labels[k] = v
			}
			row.PublicIP, row.PrivateIP = it.Attrs["ipv4"], it.Attrs["private_ip"]
			out = append(out, row)
		}
	}
	return out, nil
}

// InventoryTTL and NormalizedInventory: DigitalOcean.
func (s digitalOceanHubSource) InventoryTTL(ctx context.Context) time.Duration {
	return s.rt.digitalOceanTTL(ctx, "")
}

func (s digitalOceanHubSource) NormalizedInventory(ctx context.Context) ([]hubs.InventoryRow, error) {
	hub := s.rt.digitalOceanHub
	if hub == nil {
		return nil, hubs.ErrNotConnected
	}
	var out []hubs.InventoryRow
	prices := map[string]float64{}
	for _, m := range []struct{ src, kind string }{{dohub.KindDroplets, hubs.KindServer}, {dohub.KindFirewalls, hubs.KindFirewall}, {dohub.KindVolumes, hubs.KindVolume}, {dohub.KindLoadBalancers, hubs.KindLoadBalancer}, {dohub.KindDomains, hubs.KindDNSZone}} {
		items, err := hub.Inventory(ctx, m.src, "")
		if errors.Is(err, dohub.ErrNotConnected) {
			return nil, hubs.ErrNotConnected
		}
		if err != nil {
			return nil, err
		}
		if m.src == dohub.KindDroplets {
			prices = s.sizePrices(ctx)
		}
		for _, it := range items {
			row := newHubInvRow(digitalOceanHubID, m.kind, it.ID, it.Name, it.Region, it.Status)
			for _, t := range it.Tags {
				row.Labels[t] = ""
			}
			row.PublicIP = it.Attrs["public_ipv4"]
			for _, ip := range it.IPs {
				if a, err := netip.ParseAddr(ip); err == nil && a.Is4() && a.IsPrivate() {
					row.PrivateIP = ip
					break
				}
			}
			if p, ok := prices[it.Size]; ok && m.src == dohub.KindDroplets {
				row.MonthlyCost = &p
			}
			out = append(out, row)
		}
	}
	return out, nil
}

// sizePrices reads the cached sizes list; a failure only drops cost, never the rows.
func (s digitalOceanHubSource) sizePrices(ctx context.Context) map[string]float64 {
	out := map[string]float64{}
	sizes, err := s.rt.digitalOceanHub.Inventory(ctx, dohub.KindSizes, "")
	if err != nil {
		return out
	}
	for _, sz := range sizes {
		if p, err := strconv.ParseFloat(sz.Attrs["price_monthly"], 64); err == nil {
			out[sz.ID] = p
		}
	}
	return out
}

// InventoryTTL and NormalizedInventory: AWS.
func (s awsHubSource) InventoryTTL(ctx context.Context) time.Duration {
	return s.rt.awsTTL(ctx, "")
}

func (s awsHubSource) NormalizedInventory(ctx context.Context) ([]hubs.InventoryRow, error) {
	if s.rt.awsHub == nil {
		return nil, hubs.ErrNotConnected
	}
	var out []hubs.InventoryRow
	for _, m := range []struct{ src, kind string }{{awshub.KindInstances, hubs.KindServer}, {awshub.KindSecurityGroups, hubs.KindFirewall}, {awshub.KindVPCs, hubs.KindNetwork}, {awshub.KindHostedZones, hubs.KindDNSZone}} {
		items, err := s.rt.awsHub.Inventory(ctx, m.src)
		if errors.Is(err, awshub.ErrNotConnected) {
			return nil, hubs.ErrNotConnected
		}
		if err != nil {
			return nil, err
		}
		for _, it := range items {
			row := newHubInvRow(awsHubID, m.kind, it.ID, it.Name, it.Location, it.Status)
			for k, v := range it.Labels {
				row.Labels[k] = v
			}
			row.PublicIP, row.PrivateIP = it.Attrs["public_ip"], it.Attrs["private_ip"]
			out = append(out, row)
		}
	}
	return out, nil
}

// NormalizedInventory: Cloudflare zones come from the synced store, so no provider call happens here.
func (s cloudflareHubSource) NormalizedInventory(ctx context.Context) ([]hubs.InventoryRow, error) {
	inv := s.rt.cloudflareInventory
	if inv == nil || s.rt.cloudflareHub == nil {
		return nil, hubs.ErrNotConnected
	}
	st, err := s.rt.cloudflareHub.Status(ctx)
	if err != nil {
		return nil, err
	}
	if !st.Connected {
		return nil, hubs.ErrNotConnected
	}
	var items []store.HubInventoryItem
	for off := 0; ; {
		page, total, err := inv.ListHubInventory(ctx, cloudflareScope(), store.HubInventoryFilter{Kind: cloudflarehub.KindZones, Limit: 500, Offset: off})
		if err != nil {
			return nil, err
		}
		items = append(items, page...)
		if off += len(page); len(page) == 0 || off >= total {
			break
		}
	}
	out := make([]hubs.InventoryRow, 0, len(items))
	for _, it := range items {
		var data struct {
			Status string `json:"status"`
		}
		_ = json.Unmarshal(it.Data, &data)
		out = append(out, newHubInvRow("cloudflare", hubs.KindDNSZone, it.ExternalID, it.Name, "global", data.Status))
	}
	return out, nil
}
