package application

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"slices"
	"strings"

	"github.com/glincker/levelrail/internal/docker"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

const (
	userNetworkInfix = "-net-"
	// userNetworkHashLen keeps names short; EnsureUserNetwork checks the owner labels, so a clash is refused.
	userNetworkHashLen = 16
)

// userNetworkName is the Docker name of a network an app's compose file declares.
// Its subnet is part of the name, so an edited subnet never edits a network in use.
func userNetworkName(prefix, appID string, n appspec.ServiceNetwork) string {
	// ref: 481db14367ef
	sum := sha256.Sum256([]byte(strings.Join([]string{appID, n.Name, n.Subnet, n.Gateway}, "\x00")))
	return NetworkPrefixOrDefault(prefix) + userNetworkInfix + hex.EncodeToString(sum[:])[:userNetworkHashLen]
}

// userNetworkOwner is the app a compose network belongs to, "" when its labels do not say.
func userNetworkOwner(labels map[string]string) string {
	if labels[docker.OwnerKindLabelKey(appspec.InstanceLabelKey)] != networkOwnerKindApp {
		return ""
	}
	return labels[docker.OwnerNameLabelKey(appspec.InstanceLabelKey)]
}

func (c *Controller) userNetwork(appID string, n appspec.ServiceNetwork) docker.UserNetwork {
	labels := map[string]string{
		docker.OwnerKindLabelKey(appspec.InstanceLabelKey): networkOwnerKindApp,
		docker.OwnerNameLabelKey(appspec.InstanceLabelKey): appID,
	}
	if c.instanceID != "" {
		labels[appspec.InstanceLabelKey] = c.instanceID
	}
	return docker.UserNetwork{Name: userNetworkName(c.networkPrefix, appID, n), Subnet: n.Subnet, Gateway: n.Gateway, Labels: labels}
}

// userNetworkRuntime fails closed: a service that asks for compose networks
// never starts without them, on a node or in a shape that cannot have them.
func (c *Controller) userNetworkRuntime(desired *store.DesiredService) (docker.UserNetworkRuntime, error) {
	local := ""
	if c.meshDB != nil {
		local = c.meshDB.LocalNodeID
	}
	if !SameNode(desired.NodeID, "", local) {
		return nil, fmt.Errorf("networks: subnets, aliases and ipv4_address are not supported on remote node %q", desired.NodeID)
	}
	rt, ok := c.runtime.(docker.UserNetworkRuntime)
	if !ok {
		return nil, errors.New("networks: subnets, aliases and ipv4_address are not supported on this node")
	}
	if desired.AppID == "" {
		return nil, errors.New("networks: the service belongs to no app, so its networks have no owner")
	}
	if desired.Runtime.HasStaticAddress() {
		if desired.Replicas > 1 {
			return nil, fmt.Errorf("networks: ipv4_address allows one replica, not %d", desired.Replicas)
		}
		if store.IsCanaryService(c.serviceName) {
			return nil, errors.New("networks: ipv4_address cannot be shared with a canary, remove the address or the canary")
		}
	}
	return rt, nil
}

// reasonUserNetworkFailed is the one condition reason for compose networks a service cannot get.
const reasonUserNetworkFailed = "EnsureNetworkFailed"

// userNetworkError marks a failure to give a service its compose networks, for its condition reason.
type userNetworkError struct{ err error }

func (e *userNetworkError) Error() string { return e.err.Error() }
func (e *userNetworkError) Unwrap() error { return e.err }

// ensureUserNetworks makes the networks desired declares and checks its fixed addresses are free.
// Callers run it before they stop anything, so a refusal leaves the serving release up.
func (c *Controller) ensureUserNetworks(ctx context.Context, desired *store.DesiredService) error {
	if desired.Runtime == nil || len(desired.Runtime.Networks) == 0 {
		return nil
	}
	rt, err := c.userNetworkRuntime(desired)
	if err != nil {
		return &userNetworkError{err}
	}
	for _, n := range desired.Runtime.Networks {
		if err := c.ensureUserNetwork(ctx, rt, desired.AppID, c.userNetwork(desired.AppID, n)); err != nil {
			return &userNetworkError{fmt.Errorf("networks.%s: %w", n.Name, err)}
		}
	}
	if err := c.checkFixedAddresses(ctx, desired); err != nil {
		return &userNetworkError{err}
	}
	return nil
}

// checkFixedAddresses refuses an ipv4_address another container already has. This service's
// own web containers may have it: they stop before the replacement joins.
func (c *Controller) checkFixedAddresses(ctx context.Context, desired *store.DesiredService) error {
	if !desired.Runtime.HasStaticAddress() {
		return nil
	}
	containers, err := c.runtime.ListByPrefix(ctx, "")
	if err != nil {
		return fmt.Errorf("networks: check who has the ipv4_address: %w", err)
	}
	for _, n := range desired.Runtime.Networks {
		if n.IPv4Address == "" {
			continue
		}
		held := docker.ContainerNetwork{Name: userNetworkName(c.networkPrefix, desired.AppID, n), IPAddress: n.IPv4Address}
		for _, cs := range containers {
			if !slices.Contains(cs.Networks, held) || (ownsContainer(c.serviceName, cs.Name) && c.ownsInstance(cs)) {
				continue
			}
			slog.Warn("application: ipv4_address is taken", slog.String("service", c.serviceName), slog.String("address", n.IPv4Address), slog.String("container", cs.Name))
			return fmt.Errorf("networks.%s: %w: ipv4_address %s is already used by another container on this network, pick another address", n.Name, docker.ErrUserNetworkRefused, n.IPv4Address)
		}
	}
	return nil
}

// ensureUserNetwork creates want. When it is refused because the app's own earlier network
// still holds the range, that network is removed first, unless a container uses it.
func (c *Controller) ensureUserNetwork(ctx context.Context, rt docker.UserNetworkRuntime, appID string, want docker.UserNetwork) error {
	err := rt.EnsureUserNetwork(ctx, want)
	if !errors.Is(err, docker.ErrUserNetworkRefused) {
		return err
	}
	removed, staleErr := c.removeStaleUserNetworks(ctx, appID, want)
	if staleErr != nil {
		return fmt.Errorf("%w (%w)", staleErr, err)
	}
	if !removed {
		return err
	}
	return rt.EnsureUserNetwork(ctx, want)
}

// desiredServiceLister is every stored service. A store without it removes nothing.
type desiredServiceLister interface {
	ListDesiredServices(ctx context.Context) ([]store.DesiredService, error)
}

// removeStaleUserNetworks removes this app's networks that overlap want and that no service
// declares any more. The networks are read before the services, so a new one counts as declared.
func (c *Controller) removeStaleUserNetworks(ctx context.Context, appID string, want docker.UserNetwork) (bool, error) {
	admin, isAdmin := c.runtime.(docker.NetworkAdmin)
	lister, canList := c.store.(desiredServiceLister)
	if !isAdmin || !canList {
		return false, nil
	}
	details, err := admin.DescribeNetworks(ctx, NetworkPrefixOrDefault(c.networkPrefix)+userNetworkInfix)
	if err != nil {
		return false, fmt.Errorf("look for an earlier network of this app: %w", err)
	}
	services, err := lister.ListDesiredServices(ctx)
	if err != nil {
		return false, fmt.Errorf("look for an earlier network of this app: %w", err)
	}
	declared := declaredUserNetworks(c.networkPrefix, services)
	removed := false
	for _, d := range details {
		if !ownUserNetwork(d, c.networkPrefix, c.instanceID, appID) || declared[d.Name] || !overlapsSubnet(d.Subnets, want.Subnet) {
			continue
		}
		gone := false
		if d.Attached == 0 {
			if gone, err = admin.RemoveNetworkIfEmpty(ctx, d.Name); err != nil {
				return removed, fmt.Errorf("remove earlier network %q: %w", d.Name, err)
			}
		}
		if !gone {
			// Same subnet under another name: only the gateway or the network name changed.
			if slices.Contains(d.Subnets, want.Subnet) {
				return removed, fmt.Errorf("subnet %s is held by this app's earlier network: the gateway (or name) cannot change while containers use the network, stop the app first", want.Subnet)
			}
			return removed, fmt.Errorf("subnet %s overlaps this app's earlier network %s, which a container still uses: stop the app first or choose a subnet that does not overlap", want.Subnet, strings.Join(d.Subnets, ", "))
		}
		removed = true
	}
	return removed, nil
}

// ownUserNetwork is true only when the name and every owner label say so.
func ownUserNetwork(d docker.NetworkDetail, prefix, instanceID, appID string) bool {
	instance, labeled := d.Labels[appspec.InstanceLabelKey]
	return strings.HasPrefix(d.Name, NetworkPrefixOrDefault(prefix)+userNetworkInfix) && labeled && instance == instanceID && userNetworkOwner(d.Labels) == appID
}

func overlapsSubnet(subnets []string, want string) bool {
	w, err := netip.ParsePrefix(want)
	return err == nil && slices.ContainsFunc(subnets, func(s string) bool {
		p, err := netip.ParsePrefix(s)
		return err == nil && p.Overlaps(w)
	})
}

// declaredUserNetworks names every compose network a stored service asks for.
func declaredUserNetworks(prefix string, services []store.DesiredService) map[string]bool {
	out := map[string]bool{}
	for _, s := range services {
		if s.Runtime == nil {
			continue
		}
		for _, n := range s.Runtime.Networks {
			out[userNetworkName(prefix, s.AppID, n)] = true
		}
	}
	return out
}

// containerLister lists containers, running or not.
type containerLister interface {
	ListByPrefix(ctx context.Context, prefix string) ([]docker.ContainerState, error)
}

// KeptUserNetworks names the compose networks that must stay: those a service declares and those
// of any container, because a stopped earlier release cannot start again without its network.
func KeptUserNetworks(ctx context.Context, runtime any, prefix string, services []store.DesiredService, details []docker.NetworkDetail) (map[string]bool, error) {
	kept := declaredUserNetworks(prefix, services)
	if !slices.ContainsFunc(details, func(d docker.NetworkDetail) bool {
		_, composeNet, _ := networkOwnerApp(prefix, d.Name, d.Labels)
		return composeNet && !kept[d.Name]
	}) {
		return kept, nil
	}
	lister, ok := runtime.(containerLister)
	if !ok {
		return nil, errors.New("container runtime does not list containers")
	}
	containers, err := lister.ListByPrefix(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}
	for _, cs := range containers {
		for _, n := range cs.Networks {
			kept[n.Name] = true
		}
	}
	return kept, nil
}

// attachUserNetworks joins cs to each of its compose networks it is not on yet.
func (c *Controller) attachUserNetworks(ctx context.Context, desired *store.DesiredService, cs docker.ContainerState) error {
	if desired.Runtime == nil {
		return nil
	}
	for _, n := range desired.Runtime.Networks {
		net := c.userNetwork(desired.AppID, n)
		if onNetwork(cs, net.Name) {
			continue
		}
		rt, err := c.userNetworkRuntime(desired)
		if err != nil {
			return &userNetworkError{err}
		}
		if err := c.ensureUserNetwork(ctx, rt, desired.AppID, net); err != nil {
			return &userNetworkError{fmt.Errorf("networks.%s: %w", n.Name, err)}
		}
		if err := rt.ConnectUserNetwork(ctx, net.Name, cs.ID, n.Aliases, n.IPv4Address); err != nil {
			return &userNetworkError{fmt.Errorf("networks.%s: %w", n.Name, err)}
		}
	}
	return nil
}

// setUserNetworkNames reconnects cs to its compose networks with or without its
// aliases and fixed address, so siblings stop or start resolving to it.
func (c *Controller) setUserNetworkNames(ctx context.Context, cs docker.ContainerState, desired *store.DesiredService, named bool) error {
	rt, ok := c.runtime.(docker.UserNetworkRuntime)
	if !ok || desired.Runtime == nil {
		return nil
	}
	for _, n := range desired.Runtime.Networks {
		name := userNetworkName(c.networkPrefix, desired.AppID, n)
		if len(n.Aliases) == 0 || !onNetwork(cs, name) {
			continue
		}
		var aliases []string
		var address string
		if named {
			aliases, address = n.Aliases, n.IPv4Address
		}
		c.invalidateSnapshot()
		if err := c.runtime.NetworkDisconnect(ctx, name, cs.ID, true); err != nil {
			return fmt.Errorf("networks.%s: disconnect %q to change its names: %w", n.Name, cs.Name, err)
		}
		if err := rt.ConnectUserNetwork(ctx, name, cs.ID, aliases, address); err != nil {
			return fmt.Errorf("networks.%s: reconnect %q: %w", n.Name, cs.Name, err)
		}
	}
	return nil
}

// workerRuntime keeps a worker on its service's networks, but the fixed address
// and the aliases stay with the web container.
func workerRuntime(rt *appspec.RuntimeOptions) *appspec.RuntimeOptions {
	if rt == nil || len(rt.Networks) == 0 {
		return rt
	}
	out := *rt
	out.Networks = make([]appspec.ServiceNetwork, len(rt.Networks))
	for i, n := range rt.Networks {
		n.IPv4Address, n.Aliases = "", nil
		out.Networks[i] = n
	}
	return &out
}

// describeOwnedNetworks lists the app networks and the compose networks of one brand prefix.
func describeOwnedNetworks(prefix string, describe func(prefix string) ([]docker.NetworkDetail, error)) ([]docker.NetworkDetail, error) {
	var out []docker.NetworkDetail
	for _, infix := range []string{appNetworkInfix, userNetworkInfix} {
		p := NetworkPrefixOrDefault(prefix) + infix
		found, err := describe(p)
		if err != nil {
			return nil, err
		}
		for _, d := range found {
			if strings.HasPrefix(d.Name, p) {
				out = append(out, d)
			}
		}
	}
	return out, nil
}

// DescribeAppNetworks lists every network this product made for apps, for ClassifyNetworks.
func DescribeAppNetworks(ctx context.Context, admin docker.NetworkAdmin, prefix string) ([]docker.NetworkDetail, error) {
	return describeOwnedNetworks(prefix, func(p string) ([]docker.NetworkDetail, error) {
		return admin.DescribeNetworks(ctx, p)
	})
}

// networkOwnerApp is the app id a network belongs to; ok is false when it is not one of ours
// by name. A compose network with no owner label has an unknown owner, "".
func networkOwnerApp(prefix, name string, labels map[string]string) (appID string, composeNet, ok bool) {
	prefix = NetworkPrefixOrDefault(prefix)
	if id, found := strings.CutPrefix(name, prefix+appNetworkInfix); found {
		return id, false, true
	}
	if strings.HasPrefix(name, prefix+userNetworkInfix) {
		return userNetworkOwner(labels), true, true
	}
	return "", false, false
}

// removeUserNetworks removes the compose networks of a deleted app that nothing uses.
// One with a missing or different owner or instance label is kept.
func (f *DeleteFinalizer) removeUserNetworks(ctx context.Context, admin docker.NetworkAdmin, ctrl *Controller, appID string) error {
	prefix := NetworkPrefixOrDefault(ctrl.networkPrefix) + userNetworkInfix
	details, err := admin.DescribeNetworks(ctx, prefix)
	if err != nil {
		return fmt.Errorf("describe networks %q: %w", prefix, err)
	}
	for _, d := range details {
		if !ownUserNetwork(d, ctrl.networkPrefix, ctrl.instanceID, appID) || d.Attached > 0 {
			continue
		}
		if _, err := admin.RemoveNetworkIfEmpty(ctx, d.Name); err != nil {
			return fmt.Errorf("remove network %q: %w", d.Name, err)
		}
	}
	return nil
}
