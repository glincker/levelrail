package cloudconn

import (
	"context"
	"net"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/hetznerhub"
)

// PTRHetzner is the part of the Hetzner hub reverse DNS reads.
type PTRHetzner interface {
	Inventory(ctx context.Context, kind string) ([]hetznerhub.Item, error)
}

// ReverseDNS is the reverse DNS state of one public address.
type ReverseDNS struct {
	IP      string `json:"ip"`
	Current string `json:"current,omitempty"`
	// Provider and ServerID are set when Levelrail can change the record itself.
	Provider   string `json:"provider,omitempty"`
	ServerID   string `json:"server_id,omitempty"`
	ServerName string `json:"server_name,omitempty"`
	// ForwardOK means the wanted name already resolves to this address, which mail receivers check.
	ForwardOK bool `json:"forward_ok"`
	Matches   bool `json:"matches"`
}

// PlanReverseDNS compares the reverse record of each address with name. A nil hz means not connected.
func PlanReverseDNS(ctx context.Context, name string, ips []string, hz PTRHetzner,
	lookupAddr, lookupHost func(context.Context, string) ([]string, error)) []ReverseDNS {
	name = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(name)), ".")
	var servers []hetznerhub.Item
	if hz != nil {
		servers, _ = hz.Inventory(ctx, hetznerhub.KindServers)
	}
	var forward []string
	if name != "" {
		forward, _ = lookupHost(ctx, name)
	}
	out := []ReverseDNS{}
	for _, raw := range ips {
		parsed := net.ParseIP(raw)
		if parsed == nil {
			continue
		}
		row := ReverseDNS{IP: parsed.String()}
		if names, err := lookupAddr(ctx, row.IP); err == nil && len(names) > 0 {
			row.Current = strings.TrimSuffix(strings.ToLower(names[0]), ".")
		}
		row.Matches = name != "" && row.Current == name
		row.ForwardOK = slices.ContainsFunc(forward, func(f string) bool { return parsed.Equal(net.ParseIP(f)) })
		want := map[string]bool{row.IP: true}
		for _, s := range servers {
			if hasIP(want, s.Attrs["ipv4"], s.Attrs["ipv6"]) {
				row.Provider, row.ServerID, row.ServerName = hetznerhub.Provider, s.ID, s.Name
				break
			}
		}
		out = append(out, row)
	}
	return out
}

// ref: 60575f72121a
