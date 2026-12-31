package spec

import (
	"fmt"
	"net/netip"
	"os"
	"slices"

	"github.com/glincker/levelrail/internal/lazyre"
)

// ServiceNetwork is one compose network a service joins next to the app
// network. Subnet and Gateway describe the network and are the same on every member.
type ServiceNetwork struct {
	Name        string   `json:"name"`
	Subnet      string   `json:"subnet,omitempty"`
	Gateway     string   `json:"gateway,omitempty"`
	IPv4Address string   `json:"ipv4_address,omitempty"`
	Aliases     []string `json:"aliases,omitempty"`
}

// networkNamePattern is the compose key; it becomes part of a Docker network name.
var networkNamePattern = lazyre.New(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,62}$`)

// rfc1918 are the only ranges a user network may use: anything else could
// shadow a public or special purpose address for the whole host.
var rfc1918 = []netip.Prefix{
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.168.0.0/16"),
}

// smallestNetworkBits is a /29: network, broadcast, gateway and room for members.
const smallestNetworkBits = 29

const (
	envMeshCIDR = "APP_MESH_CIDR"
	// DefaultMeshRange equals network.DefaultMeshCIDR, which a test there checks.
	DefaultMeshRange = "10.181.0.0/16"
)

// meshRange is refused even while the mesh is off: enabling it later must not break routes.
// An invalid value falls back to the default, as it does for the mesh itself.
func meshRange() netip.Prefix {
	// ref: db45c75d7b74
	if p, err := netip.ParsePrefix(os.Getenv(envMeshCIDR)); err == nil && p.Addr().Is4() {
		return p
	}
	return netip.MustParsePrefix(DefaultMeshRange)
}

// ParseNetworkSubnet reads a private IPv4 subnet written as its first address.
func ParseNetworkSubnet(s string) (netip.Prefix, error) {
	p, err := netip.ParsePrefix(s)
	if err != nil || !p.Addr().Is4() {
		return netip.Prefix{}, fmt.Errorf("must be an IPv4 subnet such as 172.28.0.0/24")
	}
	if p != p.Masked() {
		return netip.Prefix{}, fmt.Errorf("must start at the network address, for example %s", p.Masked())
	}
	if !slices.ContainsFunc(rfc1918, func(r netip.Prefix) bool { return r.Bits() <= p.Bits() && r.Contains(p.Addr()) }) {
		return netip.Prefix{}, fmt.Errorf("must be inside 10.0.0.0/8, 172.16.0.0/12 or 192.168.0.0/16")
	}
	if p.Bits() > smallestNetworkBits {
		return netip.Prefix{}, fmt.Errorf("must be a /%d or larger", smallestNetworkBits)
	}
	if widest := runtimeLimit(envRuntimeNetworkBits, defaultRuntimeNetworkBits); p.Bits() < widest {
		return netip.Prefix{}, fmt.Errorf("must be a /%d or smaller (setting %s)", widest, envRuntimeNetworkBits)
	}
	if mesh := meshRange(); p.Overlaps(mesh) {
		return netip.Prefix{}, fmt.Errorf("overlaps %s, the private network between servers", mesh)
	}
	return p, nil
}

// HasStaticAddress reports a fixed address, which only one container can hold at a time.
func (r *RuntimeOptions) HasStaticAddress() bool {
	return r != nil && slices.ContainsFunc(r.Networks, func(n ServiceNetwork) bool { return n.IPv4Address != "" })
}

func (r *RuntimeOptions) validateNetworks() error {
	if limit := runtimeLimit(envRuntimeExtraHostsMax, defaultRuntimeExtraHostsMax); len(r.Networks) > limit {
		return fmt.Errorf("runtime.networks: at most %d networks", limit)
	}
	var subnets []netip.Prefix
	names := map[string]bool{}
	for i, n := range r.Networks {
		if err := n.Validate(); err != nil {
			return fmt.Errorf("runtime.networks[%d].%w", i, err)
		}
		if names[n.Name] {
			return fmt.Errorf("runtime.networks[%d].name: duplicate network name", i)
		}
		names[n.Name] = true
		if n.Subnet == "" {
			continue
		}
		subnet, err := ParseNetworkSubnet(n.Subnet)
		if err != nil {
			return fmt.Errorf("runtime.networks[%d].subnet: %w", i, err)
		}
		if slices.ContainsFunc(subnets, subnet.Overlaps) {
			return fmt.Errorf("runtime.networks[%d].subnet: overlaps another network of this service", i)
		}
		subnets = append(subnets, subnet)
	}
	return nil
}

// Validate checks one membership; errors start with the field name.
func (n ServiceNetwork) Validate() error {
	if !networkNamePattern.MatchString(n.Name) {
		return fmt.Errorf("name: must be at most 63 letters, digits, dots, dashes or underscores")
	}
	if limit := runtimeLimit(envRuntimeExtraHostsMax, defaultRuntimeExtraHostsMax); len(n.Aliases) > limit {
		return fmt.Errorf("aliases: at most %d names", limit)
	}
	for _, a := range n.Aliases {
		if !hostnamePattern.MatchString(a) {
			return fmt.Errorf("aliases: must be host names")
		}
	}
	return n.validateAddresses()
}

func (n ServiceNetwork) validateAddresses() error {
	if n.Subnet == "" {
		if n.Gateway != "" {
			return fmt.Errorf("gateway: needs a subnet")
		}
		if n.IPv4Address != "" {
			return fmt.Errorf("ipv4_address: needs a network with a subnet")
		}
		return nil
	}
	subnet, err := ParseNetworkSubnet(n.Subnet)
	if err != nil {
		return fmt.Errorf("subnet: %w", err)
	}
	gateway := subnet.Addr().Next()
	if n.Gateway != "" {
		if gateway, err = hostAddress(subnet, n.Gateway); err != nil {
			return fmt.Errorf("gateway: %w", err)
		}
	}
	if n.IPv4Address != "" {
		addr, err := hostAddress(subnet, n.IPv4Address)
		if err != nil {
			return fmt.Errorf("ipv4_address: %w", err)
		}
		if addr == gateway {
			return fmt.Errorf("ipv4_address: %s is the gateway of the network", addr)
		}
	}
	return nil
}

// hostAddress parses an address a member can use: inside the subnet and not
// its network or broadcast address.
func hostAddress(subnet netip.Prefix, s string) (netip.Addr, error) {
	a, err := netip.ParseAddr(s)
	if err != nil || !a.Is4() {
		return netip.Addr{}, fmt.Errorf("must be an IPv4 address")
	}
	if !subnet.Contains(a) || a == subnet.Addr() || !subnet.Contains(a.Next()) {
		return netip.Addr{}, fmt.Errorf("must be a usable address inside %s", subnet)
	}
	return a, nil
}

// composeNetworks renders the memberships for export. The default network is
// listed too, since every service keeps the shared app network.
func (r *RuntimeOptions) composeNetworks() map[string]any {
	out := map[string]any{"default": map[string]any{}}
	for _, n := range r.Networks {
		cfg := map[string]any{}
		if len(n.Aliases) > 0 {
			cfg["aliases"] = n.Aliases
		}
		if n.IPv4Address != "" {
			cfg["ipv4_address"] = n.IPv4Address
		}
		out[n.Name] = cfg
	}
	return out
}

// ComposeNetworkDefinition is the top level networks entry for an exported file.
func (n ServiceNetwork) ComposeNetworkDefinition() map[string]any {
	if n.Subnet == "" {
		return map[string]any{}
	}
	pool := map[string]any{"subnet": n.Subnet}
	if n.Gateway != "" {
		pool["gateway"] = n.Gateway
	}
	return map[string]any{"ipam": map[string]any{"config": []any{pool}}}
}
