package docker

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strings"

	dockernetwork "github.com/docker/docker/api/types/network"
)

const reservedNetworkSuffix = "-cloudflared-edge"

// ErrReservedNetwork means something tried to join the tunnel connector's network.
var ErrReservedNetwork = errors.New("network is reserved for the tunnel connector")

// ReservedNetworkName is the network only containerName (the connector) may join.
func ReservedNetworkName(containerName string) string {
	// ref: 5c706346034a
	return strings.TrimSuffix(containerName, "-cloudflared") + reservedNetworkSuffix
}

// IsReservedNetwork reports whether name belongs to a tunnel connector.
func IsReservedNetwork(name string) bool { return strings.HasSuffix(name, reservedNetworkSuffix) }

// A neighbour on the connector's link could impersonate it, so only its own spec may join.
func refuseReservedNetwork(spec ContainerSpec) error {
	if spec.ReservedNetwork {
		return nil
	}
	names := []string{spec.NetworkMode}
	if spec.Network != nil {
		names = append(names, spec.Network.Name)
	}
	for _, n := range names {
		if IsReservedNetwork(n) {
			return fmt.Errorf("docker: container %q cannot join %q: %w", spec.Name, n, ErrReservedNetwork)
		}
	}
	return nil
}

// EnsureReservedNetwork creates or repairs the connector's network and returns its IPv4 subnet.
func (c *Client) EnsureReservedNetwork(ctx context.Context, name string) (netip.Prefix, error) {
	// Podman may not report the isolation option back, which would recreate the network every pass.
	opts := IsolatedNetworkOptions{DisableICC: true, Pooled: true, Recreate: !c.isPodman(ctx)}
	if _, _, err := c.EnsureIsolatedNetwork(ctx, name, opts); err != nil {
		return netip.Prefix{}, err
	}
	inspect, err := c.cli.NetworkInspect(ctx, name, dockernetwork.InspectOptions{})
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("docker: inspect network %q: %w", name, err)
	}
	for _, cfg := range inspect.IPAM.Config {
		if p, err := netip.ParsePrefix(cfg.Subnet); err == nil && p.Addr().Is4() {
			return p, nil
		}
	}
	return netip.Prefix{}, fmt.Errorf("docker: network %q has no IPv4 subnet", name)
}
