package docker

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	cerrdefs "github.com/containerd/errdefs"
	dockernetwork "github.com/moby/moby/api/types/network"
	dockerclient "github.com/moby/moby/client"
)

const (
	iccOption           = "com.docker.network.bridge.enable_icc"
	gatewayModeIPv4     = "com.docker.network.bridge.gateway_mode_ipv4"
	gatewayModeIPv6     = "com.docker.network.bridge.gateway_mode_ipv6"
	gatewayModeIsolated = "isolated"
	// isolatedGatewayEngine is the first Docker Engine major that knows the isolated gateway mode.
	isolatedGatewayEngine = 28
)

// IsolatedNetworkOptions are the isolation settings for a plugin network.
type IsolatedNetworkOptions struct {
	// Internal removes the gateway, so members cannot reach anything outside the network.
	Internal bool
	// DisableICC blocks container to container traffic on the bridge.
	DisableICC bool
	// Recreate replaces an existing network whose settings differ. Docker cannot
	// change these in place, so attached containers are disconnected first.
	Recreate bool
	// ReplaceInternal replaces an existing gateway-less network when this one has a
	// gateway, without touching other differences. It heals a mode change made while
	// the control plane was down.
	ReplaceInternal bool
	// Pooled takes the subnet from the configured network pool.
	Pooled bool
	// NoHostAccess also keeps members of an Internal network from the host itself. It is
	// an error on an engine without that mode, never a weaker network.
	NoHostAccess bool
}

// ErrHostIsolationUnsupported means the engine cannot keep a network from reaching the host.
var ErrHostIsolationUnsupported = errors.New("the container engine cannot cut a network off from the host")

// CheckHostIsolation returns nil only when NoHostAccess is known to work on this engine.
func (c *Client) CheckHostIsolation(ctx context.Context) error {
	if c.isPodman(ctx) {
		return fmt.Errorf("docker: podman: %w", ErrHostIsolationUnsupported)
	}
	version, err := c.ServerVersion(ctx)
	if err != nil {
		return fmt.Errorf("docker: check host isolation: %w", err)
	}
	major, _, _ := strings.Cut(strings.TrimPrefix(version, "v"), ".")
	if n, err := strconv.Atoi(major); err != nil || n < isolatedGatewayEngine {
		return fmt.Errorf("docker: engine %q: %w", version, ErrHostIsolationUnsupported)
	}
	return nil
}

func (o IsolatedNetworkOptions) matches(in dockernetwork.Inspect) bool {
	iccOff := in.Options[iccOption] == "false"
	return in.Internal == o.Internal && iccOff == o.DisableICC
}

// EnsureIsolatedNetwork creates name with the given isolation. It reports
// whether it created a network, so a caller can restart members that were
// disconnected by a replacement. An existing network that differs is kept
// unless opts.Recreate is set, so a default install never loses connectivity.
func (c *Client) EnsureIsolatedNetwork(ctx context.Context, name string, opts IsolatedNetworkOptions) (string, bool, error) {
	if opts.NoHostAccess {
		if !opts.Internal {
			return "", false, fmt.Errorf("docker: network %q: no host access needs an internal network", name)
		}
		if err := c.CheckHostIsolation(ctx); err != nil {
			return "", false, err
		}
	}
	inspect, err := c.networkInspect(ctx, name)
	switch {
	case err == nil:
		replace := opts.Recreate || (opts.ReplaceInternal && inspect.Internal && !opts.Internal)
		if opts.matches(inspect) || !replace {
			return inspect.ID, false, nil
		}
		if err := c.removeNetwork(ctx, name, false); err != nil {
			return "", false, err
		}
	case !cerrdefs.IsNotFound(err):
		return "", false, fmt.Errorf("docker: inspect network %q: %w", name, err)
	}

	create := dockerclient.NetworkCreateOptions{Driver: "bridge", Labels: c.networkLabels(name), Internal: opts.Internal}
	if opts.DisableICC {
		create.Options = map[string]string{iccOption: "false"}
	}
	if opts.NoHostAccess {
		if create.Options == nil {
			create.Options = map[string]string{}
		}
		create.Options[gatewayModeIPv4], create.Options[gatewayModeIPv6] = gatewayModeIsolated, gatewayModeIsolated
	}
	if opts.Pooled && c.pool != nil {
		id, err := c.alloc.create(ctx, c.cli, *c.pool, name, create.Labels, func(o *dockerclient.NetworkCreateOptions) {
			o.Options, o.Internal = create.Options, create.Internal
		})
		if err != nil {
			return "", false, fmt.Errorf("docker: create network %q: %w", name, err)
		}
		return id, true, nil
	}
	resp, err := c.cli.NetworkCreate(ctx, name, create)
	if err != nil {
		return "", false, fmt.Errorf("docker: create network %q: %w", name, err)
	}
	return resp.ID, true, nil
}
