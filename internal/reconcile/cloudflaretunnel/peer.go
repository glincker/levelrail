package cloudflaretunnel

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/tunnelpeer"
)

// hostNetworkNote is shown when the connector shares the host's addresses.
const hostNetworkNote = "visitor addresses are not restored on host networking, because the connector cannot be told apart from other local processes"

// NetworkName is the connector's own network, which nothing else may join.
func NetworkName(prefix string) string { return docker.ReservedNetworkName(ContainerName(prefix)) }

// reservedNetworker is the runtime capability that provides that network.
type reservedNetworker interface {
	EnsureReservedNetwork(ctx context.Context, name string) (netip.Prefix, error)
}

func (c *Controller) ensureNetwork(ctx context.Context) (netip.Prefix, error) {
	n, ok := c.runtime.(reservedNetworker)
	if !ok {
		return netip.Prefix{}, errors.New("this container runtime cannot create the tunnel network")
	}
	subnet, err := n.EnsureReservedNetwork(ctx, NetworkName(c.prefix))
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("ensure tunnel network: %w", err)
	}
	return subnet, nil
}

func hostNetworkOptIn() bool {
	return strings.EqualFold(strings.TrimSpace(os.Getenv(networkEnv)), "host")
}

func onlyOn(s *docker.ContainerState, network string) bool {
	return len(s.Networks) == 1 && s.Networks[0].Name == network
}

func hostNetworked(s *docker.ContainerState) bool {
	// ref: a42d0c0d5dea
	if hostNetworkOptIn() {
		return true
	}
	if s == nil {
		return false
	}
	for _, n := range s.Networks {
		if n.Name == "host" {
			return true
		}
	}
	return false
}

// publishPeer hands the request path the connector as this pass left it; a
// different fingerprint drops the cached address.
func (c *Controller) publishPeer(ctx context.Context, subnet netip.Prefix) {
	fingerprint := ""
	if s, err := c.runtime.InspectByName(ctx, ContainerName(c.prefix)); err == nil && s != nil {
		fingerprint = fmt.Sprintf("%s %t %v", s.ID, s.Running, s.Networks)
	}
	tunnelpeer.Enable(tunnelpeer.Source{Lookup: c.connectorAddrs, Subnet: subnet, Fingerprint: fingerprint})
}

// connectorAddrs is read live on behalf of requests, so it re-checks that the
// tunnel is still on, the container is ours and it sits on its own network only.
func (c *Controller) connectorAddrs(ctx context.Context) ([]netip.Addr, error) {
	settings, err := c.store.GetCloudflareTunnelSettings(ctx)
	if err != nil || !settings.Enabled {
		return nil, err
	}
	state, err := c.runtime.InspectByName(ctx, ContainerName(c.prefix))
	if err != nil || state == nil || !state.Running || !c.owns(state) || hostNetworked(state) || !onlyOn(state, NetworkName(c.prefix)) {
		return nil, err
	}
	a, err := netip.ParseAddr(state.Networks[0].IPAddress)
	if err != nil {
		return nil, fmt.Errorf("connector address: %w", err)
	}
	return []netip.Addr{a.Unmap()}, nil
}
