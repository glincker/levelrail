package docker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"

	cerrdefs "github.com/containerd/errdefs"

	dockernetwork "github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
)

// ErrUserNetworkRefused marks a network that cannot be made as asked, so a
// retry does not help until the compose file or the host changes.
var ErrUserNetworkRefused = errors.New("network refused")

// UserNetwork is one network an app's compose file declares. Labels name its owner.
type UserNetwork struct {
	Name    string
	Subnet  string
	Gateway string
	Labels  map[string]string
}

// UserNetworkRuntime is the optional surface a local Docker client offers for
// compose networks; remote node transports do not implement it.
type UserNetworkRuntime interface {
	EnsureUserNetwork(ctx context.Context, n UserNetwork) error
	ConnectUserNetwork(ctx context.Context, name, containerID string, aliases []string, ipv4 string) error
}

// EnsureUserNetwork implements UserNetworkRuntime. It only ever makes a plain
// bridge, and never adopts a network whose labels or subnet are not the asked ones.
func (c *Client) EnsureUserNetwork(ctx context.Context, n UserNetwork) error {
	// ref: e78313991209
	labels := mergeNetworkLabels(c.withInstanceLabel(nil), n.Labels)
	found, err := c.networkInspect(ctx, n.Name)
	if err == nil {
		return matchUserNetwork(found.Network, n, labels)
	}
	if !cerrdefs.IsNotFound(err) {
		return fmt.Errorf("docker: inspect network %q: %w", n.Name, err)
	}
	if n.Subnet == "" {
		if _, err = c.EnsureLabeledNetwork(ctx, n.Name, n.Labels); err != nil && !cerrdefs.IsConflict(err) {
			return err
		}
	} else if err = c.alloc.createFixed(ctx, c.cli, c.pool, n, labels); err != nil && !cerrdefs.IsConflict(err) {
		return err
	}
	// Another service of the app may have made it first, so check what is there now.
	if found, err = c.networkInspect(ctx, n.Name); err != nil {
		return fmt.Errorf("docker: inspect network %q: %w", n.Name, err)
	}
	return matchUserNetwork(found.Network, n, labels)
}

// ConnectUserNetwork implements UserNetworkRuntime.
func (c *Client) ConnectUserNetwork(ctx context.Context, name, containerID string, aliases []string, ipv4 string) error {
	settings := &dockernetwork.EndpointSettings{Aliases: aliases}
	if ipv4 != "" {
		addr, err := netip.ParseAddr(ipv4)
		if err != nil {
			return fmt.Errorf("docker: ipv4_address %q: %w", ipv4, err)
		}
		settings.IPAMConfig = &dockernetwork.EndpointIPAMConfig{IPv4Address: addr}
	}
	return c.connectNetwork(ctx, name, containerID, settings)
}

func matchUserNetwork(have dockernetwork.Network, want UserNetwork, labels map[string]string) error {
	if have.Driver != "bridge" || !ownerLabelsMatch(have.Labels, labels) {
		return fmt.Errorf("docker: %w: %q already exists and was not made for this app", ErrUserNetworkRefused, want.Name)
	}
	if want.Subnet == "" {
		return nil
	}
	for _, p := range networkSubnets(have) {
		if p.String() == want.Subnet {
			return nil
		}
	}
	return fmt.Errorf("docker: %w: %q exists without subnet %s", ErrUserNetworkRefused, want.Name, want.Subnet)
}

// createFixed makes n on exactly the subnet it asks for, or refuses when
// anything on this host already uses part of it.
func (a *poolAllocator) createFixed(ctx context.Context, api networkAPI, pool *NetworkPool, n UserNetwork, labels map[string]string) error {
	subnet, err := netip.ParsePrefix(n.Subnet)
	if err != nil {
		return fmt.Errorf("docker: subnet %q: %w", n.Subnet, err)
	}
	cfg := dockernetwork.IPAMConfig{Subnet: subnet}
	if n.Gateway != "" {
		if cfg.Gateway, err = netip.ParseAddr(n.Gateway); err != nil {
			return fmt.Errorf("docker: gateway %q: %w", n.Gateway, err)
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()

	res, err := api.NetworkList(ctx, dockerclient.NetworkListOptions{Filters: make(dockerclient.Filters)})
	if err != nil {
		return fmt.Errorf("docker: list networks for subnet %s: %w", subnet, err)
	}
	for _, other := range res.Items {
		if other.Name == n.Name {
			return nil // made by a parallel pass; the caller verifies it
		}
		if overlapsAny(subnet, networkSubnets(other.Network)) {
			// App users read this error, and the other network may not be theirs to know about.
			slog.Warn("docker: subnet of a compose network is taken", slog.String("network", n.Name), slog.String("subnet", subnet.String()), slog.String("taken_by", other.Name))
			return fmt.Errorf("docker: %w: subnet %s overlaps a network already on this server, pick another subnet", ErrUserNetworkRefused, subnet)
		}
	}
	if pool != nil && pool.Base.Overlaps(subnet) {
		return fmt.Errorf("docker: %w: subnet %s overlaps %s, which this server hands out to apps, pick another subnet", ErrUserNetworkRefused, subnet, pool.Base)
	}
	if overlapsAny(subnet, append(hostPrefixes(), podmanDefaultSubnet)) {
		return fmt.Errorf("docker: %w: subnet %s overlaps a network this server is connected to, pick another subnet", ErrUserNetworkRefused, subnet)
	}
	if _, err := api.NetworkCreate(ctx, n.Name, dockerclient.NetworkCreateOptions{
		Driver: "bridge", Labels: labels, IPAM: &dockernetwork.IPAM{Config: []dockernetwork.IPAMConfig{cfg}},
	}); err != nil {
		return fmt.Errorf("docker: create network %q with subnet %s: %w", n.Name, subnet, err)
	}
	return nil
}
