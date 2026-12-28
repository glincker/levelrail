package cloudconn

import (
	"context"
	"errors"
	"fmt"
	"net"
	"slices"
	"strconv"
	"strings"

	"github.com/glincker/levelrail/internal/dohub"
	"github.com/glincker/levelrail/internal/hetznerhub"
)

// Port fix states.
const (
	PortFixNoServer   = "no_cloud_server"
	PortFixNoFirewall = "no_firewall"
	PortFixOpen       = "already_open"
	PortFixMissing    = "missing"
)

// ErrNothingToFix is returned by Apply when the plan adds no rule.
var ErrNothingToFix = errors.New("cloudconn: no firewall rule is missing")

var portFixPorts = []int{80, 443}

var portFixSources = []string{"0.0.0.0/0", "::/0"}

// PortFixHetzner is the part of the Hetzner hub the port fix reads and writes.
type PortFixHetzner interface {
	Inventory(ctx context.Context, kind string) ([]hetznerhub.Item, error)
	GetFirewall(ctx context.Context, id string) (hetznerhub.Firewall, error)
	SetFirewallRules(ctx context.Context, id string, rules []hetznerhub.FirewallRule) ([]hetznerhub.Action, error)
}

// PortFixDigitalOcean is the part of the DigitalOcean hub the port fix reads and writes.
type PortFixDigitalOcean interface {
	Inventory(ctx context.Context, kind, domain string) ([]dohub.Item, error)
	GetFirewall(ctx context.Context, id string) (dohub.Firewall, error)
	SetFirewallRules(ctx context.Context, cur dohub.Firewall, inbound, outbound []dohub.FirewallRule) (dohub.Firewall, error)
}

// PortFix is the preview of opening 80 and 443 on the firewall of the server that answers a domain.
type PortFix struct {
	Status       string `json:"status"`
	Provider     string `json:"provider,omitempty"`
	ServerID     string `json:"server_id,omitempty"`
	ServerName   string `json:"server_name,omitempty"`
	FirewallID   string `json:"firewall_id,omitempty"`
	FirewallName string `json:"firewall_name,omitempty"`
	// SharedWith counts every resource the firewall applies to, this server included.
	SharedWith int   `json:"shared_with,omitempty"`
	Missing    []int `json:"missing_ports"`
	// Unread names connected providers whose servers could not be listed.
	Unread []string `json:"unread,omitempty"`

	hzRules []hetznerhub.FirewallRule
	doFW    dohub.Firewall
}

// PlanPortFix finds the cloud server holding one of ips and the inbound 80 and 443 rules it lacks.
// A nil hub means that provider is not connected.
func PlanPortFix(ctx context.Context, ips []string, hz PortFixHetzner, do PortFixDigitalOcean) (PortFix, error) {
	// ref: ea65317149f9
	want := map[string]bool{}
	for _, ip := range ips {
		if p := net.ParseIP(ip); p != nil {
			want[p.String()] = true
		}
	}
	none := PortFix{Status: PortFixNoServer, Missing: []int{}}
	if hz != nil {
		items, err := hz.Inventory(ctx, hetznerhub.KindServers)
		if err != nil {
			none.Unread = append(none.Unread, hetznerhub.Provider)
		}
		for _, it := range items {
			if hasIP(want, it.Attrs["ipv4"], it.Attrs["ipv6"]) {
				return planHetzner(ctx, hz, it)
			}
		}
	}
	if do != nil {
		items, err := do.Inventory(ctx, dohub.KindDroplets, "")
		if err != nil {
			none.Unread = append(none.Unread, dohub.Provider)
		}
		for _, it := range items {
			if hasIP(want, it.IPs...) {
				return planDigitalOcean(ctx, do, it, items)
			}
		}
	}
	return none, nil
}

// Same reports whether the plan still is the previewed one: same firewall, ports and reach.
func (p PortFix) Same(firewallID string, missing []int, sharedWith int) bool {
	return p.FirewallID == firewallID && p.SharedWith == sharedWith && slices.Equal(p.Missing, missing)
}

// Apply writes the missing rules of a plan made by PlanPortFix, keeping every existing rule.
func (p PortFix) Apply(ctx context.Context, hz PortFixHetzner, do PortFixDigitalOcean) error {
	if p.Status != PortFixMissing {
		return ErrNothingToFix
	}
	switch p.Provider {
	case hetznerhub.Provider:
		rules := slices.Clone(p.hzRules)
		for _, port := range p.Missing {
			rules = append(rules, hetznerhub.FirewallRule{
				Direction: "in", Protocol: "tcp", Port: strconv.Itoa(port),
				SourceIPs: slices.Clone(portFixSources), DestinationIPs: []string{}, Description: "web traffic",
			})
		}
		_, err := hz.SetFirewallRules(ctx, p.FirewallID, rules)
		return err
	case dohub.Provider:
		in := slices.Clone(p.doFW.InboundRules)
		for _, port := range p.Missing {
			in = append(in, dohub.FirewallRule{Protocol: "tcp", Ports: strconv.Itoa(port),
				Sources: &dohub.RuleTarget{Addresses: slices.Clone(portFixSources)}})
		}
		_, err := do.SetFirewallRules(ctx, p.doFW, in, p.doFW.OutboundRules)
		return err
	}
	return fmt.Errorf("cloudconn: unknown provider %q", p.Provider)
}

func hasIP(want map[string]bool, ips ...string) bool {
	for _, ip := range ips {
		// Hetzner reports the IPv6 of a server as a /64 prefix.
		if _, block, err := net.ParseCIDR(ip); err == nil {
			for w := range want {
				if block.Contains(net.ParseIP(w)) {
					return true
				}
			}
			continue
		}
		if p := net.ParseIP(ip); p != nil && want[p.String()] {
			return true
		}
	}
	return false
}

// portCovers reports whether a provider port expression includes port.
func portCovers(expr string, port int) bool {
	switch expr {
	case "0", "all", "any":
		return true
	}
	lo, hi, ranged := strings.Cut(expr, "-")
	a, err := strconv.Atoi(lo)
	if err != nil {
		return false
	}
	if !ranged {
		return a == port
	}
	b, err := strconv.Atoi(hi)
	return err == nil && a <= port && port <= b
}

func missingPorts(open func(int) bool) []int {
	out := []int{}
	for _, port := range portFixPorts {
		if !open(port) {
			out = append(out, port)
		}
	}
	return out
}

func planHetzner(ctx context.Context, hz PortFixHetzner, srv hetznerhub.Item) (PortFix, error) {
	plan := PortFix{Provider: hetznerhub.Provider, ServerID: srv.ID, ServerName: srv.Name, Status: PortFixNoFirewall, Missing: []int{}}
	var fws []hetznerhub.Firewall
	for _, id := range strings.Split(srv.Attrs["firewall_ids"], ",") {
		if id == "" {
			continue
		}
		fw, err := hz.GetFirewall(ctx, id)
		if err != nil {
			return PortFix{}, fmt.Errorf("cloudconn: read firewall: %w", err)
		}
		fws = append(fws, fw)
	}
	if len(fws) == 0 {
		return plan, nil
	}
	plan.Missing = missingPorts(func(port int) bool {
		for _, fw := range fws {
			for _, r := range fw.Rules {
				if r.Direction == "in" && r.Protocol == "tcp" && portCovers(r.Port, port) && slices.Contains(r.SourceIPs, "0.0.0.0/0") {
					return true
				}
			}
		}
		return false
	})
	fw := fws[0]
	plan.FirewallID, plan.FirewallName, plan.SharedWith, plan.hzRules = fw.ID, fw.Name, fw.AppliedTo, fw.Rules
	plan.Status = PortFixOpen
	if len(plan.Missing) > 0 {
		plan.Status = PortFixMissing
	}
	return plan, nil
}

// digitalOceanReach counts the droplets fw applies to, by id or by tag.
func digitalOceanReach(fw dohub.Firewall, droplets []dohub.Item) int {
	reached := map[string]bool{}
	for _, id := range fw.DropletIDs {
		reached[strconv.FormatInt(id, 10)] = true
	}
	for _, d := range droplets {
		if slices.ContainsFunc(fw.Tags, func(t string) bool { return dohub.ContainsTag(d.Tags, t) }) {
			reached[d.ID] = true
		}
	}
	return len(reached)
}

func planDigitalOcean(ctx context.Context, do PortFixDigitalOcean, srv dohub.Item, droplets []dohub.Item) (PortFix, error) {
	plan := PortFix{Provider: dohub.Provider, ServerID: srv.ID, ServerName: srv.Name, Status: PortFixNoFirewall, Missing: []int{}}
	rows, err := do.Inventory(ctx, dohub.KindFirewalls, "")
	if err != nil {
		return PortFix{}, fmt.Errorf("cloudconn: list firewalls: %w", err)
	}
	dropletID, err := strconv.ParseInt(srv.ID, 10, 64)
	if err != nil {
		return PortFix{}, fmt.Errorf("cloudconn: droplet id: %w", err)
	}
	var fws []dohub.Firewall
	for _, row := range rows {
		fw, err := do.GetFirewall(ctx, row.ID)
		if err != nil {
			return PortFix{}, fmt.Errorf("cloudconn: read firewall: %w", err)
		}
		tagged := slices.ContainsFunc(fw.Tags, func(t string) bool { return dohub.ContainsTag(srv.Tags, t) })
		if tagged || slices.Contains(fw.DropletIDs, dropletID) {
			fws = append(fws, fw)
		}
	}
	if len(fws) == 0 {
		return plan, nil
	}
	plan.Missing = missingPorts(func(port int) bool {
		for _, fw := range fws {
			for _, r := range fw.InboundRules {
				if r.Protocol == "tcp" && portCovers(r.Ports, port) && r.Sources != nil && slices.Contains(r.Sources.Addresses, "0.0.0.0/0") {
					return true
				}
			}
		}
		return false
	})
	fw := fws[0]
	plan.FirewallID, plan.FirewallName, plan.SharedWith, plan.doFW = fw.ID, fw.Name, digitalOceanReach(fw, droplets), fw
	plan.Status = PortFixOpen
	if len(plan.Missing) > 0 {
		plan.Status = PortFixMissing
	}
	return plan, nil
}
