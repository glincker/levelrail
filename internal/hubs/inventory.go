package hubs

import (
	"context"
	"errors"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"
)

// Normalized kinds shared by every hub in the cross-hub inventory.
const (
	KindServer       = "server"
	KindFirewall     = "firewall"
	KindNetwork      = "network"
	KindVolume       = "volume"
	KindDNSZone      = "dns_zone"
	KindLoadBalancer = "load_balancer"
)

// ErrNotConnected is returned by NormalizedInventory when the hub has no stored connection yet.
var ErrNotConnected = errors.New("hub is not connected")

// LinkRef points at a registered Levelrail node.
type LinkRef struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// InventoryRow is one provider object in the cross-hub view.
type InventoryRow struct {
	Hub         string            `json:"hub"`
	Kind        string            `json:"kind"`
	ID          string            `json:"id"`
	Name        string            `json:"name"`
	Region      string            `json:"region"`
	State       string            `json:"state"`
	PublicIP    string            `json:"public_ip,omitempty"`
	PrivateIP   string            `json:"private_ip,omitempty"`
	Labels      map[string]string `json:"labels"`
	MonthlyCost *float64          `json:"monthly_cost,omitempty"`
	LinkedNode  *LinkRef          `json:"linked_node,omitempty"`
	LinkedApp   string            `json:"linked_app,omitempty"`
	URL         string            `json:"url"`
}

// NormalizedInventory is an optional capability: the hub maps its cached inventory reads to rows.
type NormalizedInventory interface {
	NormalizedInventory(ctx context.Context) ([]InventoryRow, error)
}

// InventoryTTL is an optional capability: how long the aggregate may reuse a hub's rows (zero means never).
type InventoryTTL interface {
	InventoryTTL(ctx context.Context) time.Duration
}

// InventoryFilter narrows the cross-hub rows. Empty fields match everything.
type InventoryFilter struct {
	Hub, Kind, Region, Q string
	Unlinked             bool
}

// Match reports whether the row passes the filter.
func (f InventoryFilter) Match(r InventoryRow) bool {
	// ref: 86783f90d7f2
	if f.Hub != "" && r.Hub != f.Hub || f.Kind != "" && r.Kind != f.Kind {
		return false
	}
	if f.Region != "" && !strings.EqualFold(r.Region, f.Region) {
		return false
	}
	if f.Unlinked && (r.LinkedNode != nil || r.LinkedApp != "") {
		return false
	}
	if f.Q == "" {
		return true
	}
	q := strings.ToLower(f.Q)
	hay := []string{r.ID, r.Name, r.PublicIP, r.PrivateIP}
	for k, v := range r.Labels {
		hay = append(hay, k, v)
	}
	return slices.ContainsFunc(hay, func(s string) bool { return strings.Contains(strings.ToLower(s), q) })
}

// NodeAddr is the part of a registered node the linker needs.
type NodeAddr struct{ ID, Name, Address string }

// Label keys that tie a provider object to a Levelrail node or app.
const (
	LabelNode = "levelrail.node"
	LabelApp  = "levelrail.app"
)

// Link fills LinkedNode and LinkedApp: an IP equal to a node address host, or a Levelrail label.
func Link(rows []InventoryRow, nodes []NodeAddr) {
	byHost := map[string]LinkRef{}
	byName := map[string]LinkRef{}
	for _, n := range nodes {
		ref := LinkRef{ID: n.ID, Name: n.Name}
		byName[n.Name], byName[n.ID] = ref, ref
		if h := addrHost(n.Address); h != "" {
			byHost[h] = ref
		}
	}
	for i := range rows {
		r := &rows[i]
		if ref, ok := byName[r.Labels[LabelNode]]; ok && r.Labels[LabelNode] != "" {
			r.LinkedNode = &ref
		}
		for _, ip := range []string{r.PublicIP, r.PrivateIP} {
			if ref, ok := byHost[ip]; ok && ip != "" && r.LinkedNode == nil {
				r.LinkedNode = &ref
			}
		}
		r.LinkedApp = r.Labels[LabelApp]
	}
}

// addrHost extracts the host from "host", "host:port" or a URL.
func addrHost(a string) string {
	a = strings.TrimSpace(a)
	if strings.Contains(a, "://") {
		if u, err := url.Parse(a); err == nil {
			return u.Hostname()
		}
	}
	if h, _, err := net.SplitHostPort(a); err == nil {
		return h
	}
	return a
}

// SortRows orders rows by hub, kind, then name so paging is stable.
func SortRows(rows []InventoryRow) {
	slices.SortStableFunc(rows, func(a, b InventoryRow) int {
		return strings.Compare(a.Hub+"\x00"+a.Kind+"\x00"+a.Name+"\x00"+a.ID, b.Hub+"\x00"+b.Kind+"\x00"+b.Name+"\x00"+b.ID)
	})
}
