package application

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

// heldReleaseAlias marks a held release's endpoint after its service names were
// taken away. The dot keeps it apart from every service name.
const heldReleaseAlias = "held.release"

// appNetworkInfix joins the network prefix and the app ID, see NetworkName.
const appNetworkInfix = "-app-"

// aliasRestoreRequeue is how soon ingress looks again after a container's names
// changed, and how long a new release is ready before the held one loses its names.
const aliasRestoreRequeue = time.Second

// reasonNameRestoreFailed is a rollback target that could not get its network names back.
const reasonNameRestoreFailed = "NameRestoreFailed"

// errNamesUnread means nobody could tell which names a container has, unlike a
// restore that was needed and failed.
var errNamesUnread = errors.New("network names could not be read")

// ServiceAlias is the name sibling containers on desired's per-app network
// reach it by.
func ServiceAlias(desired *store.DesiredService) string { return serviceAlias(desired) }

// NameWithheld reports whether cs is a held release that no longer answers to
// its service names. A rollback gives them back, which reconnects cs and moves
// its published port, so traffic should not reach cs before that.
func NameWithheld(ctx context.Context, rt any, appID string, cs docker.ContainerState) (bool, error) {
	if appID == "" {
		return false, nil
	}
	aliaser, ok := networkAliaser(rt)
	if !ok {
		return withheldByInspect(ctx, rt, appID, cs)
	}
	cs, err := withNetworks(ctx, aliaser, cs)
	if err != nil {
		return false, err
	}
	return nameWithheld(ctx, aliaser, appID, cs)
}

// nameWithheld is NameWithheld for a container whose networks are known.
func nameWithheld(ctx context.Context, aliaser docker.NetworkAliasRuntime, appID string, cs docker.ContainerState) (bool, error) {
	i := slices.IndexFunc(cs.Networks, func(n docker.ContainerNetwork) bool { return strings.HasSuffix(n.Name, appNetworkInfix+appID) })
	if i < 0 {
		return false, nil
	}
	aliases, err := aliaser.NetworkAliases(ctx, cs.Networks[i].Name, cs.ID)
	if err != nil {
		return false, fmt.Errorf("%w: aliases of %q: %w", errNamesUnread, cs.Name, err)
	}
	return slices.Contains(aliases, heldReleaseAlias), nil
}

// withheldByInspect is NameWithheld for a node whose agent can no longer read or
// set aliases, such as one downgraded while it held a release.
func withheldByInspect(ctx context.Context, rt any, appID string, cs docker.ContainerState) (bool, error) {
	inspector, ok := rt.(docker.ContainerDetailInspector)
	owner := cs.Labels[appspec.InstanceLabelKey]
	if !ok || owner == "" {
		return false, nil
	}
	details, err := inspector.InspectContainerDetails(ctx, docker.DetailQuery{
		NamePrefix: cs.Name, LabelKey: appspec.InstanceLabelKey, LabelValue: owner, IDs: []string{cs.ID}, SkipImageDigests: true,
	})
	if errors.Is(err, docker.ErrDetailUnsupported) {
		return false, nil
	}
	i := slices.IndexFunc(details, func(d docker.ContainerDetail) bool { return d.ID == cs.ID })
	if i < 0 {
		if err == nil {
			err = errors.New("the node did not report the container")
		}
		return false, fmt.Errorf("%w: inspect %q: %w", errNamesUnread, cs.Name, err)
	}
	return slices.ContainsFunc(details[i].Networks, func(n docker.ContainerNetworkDetail) bool {
		return strings.HasSuffix(n.Name, appNetworkInfix+appID) && slices.Contains(n.Aliases, heldReleaseAlias)
	}), nil
}

// networkAliaser returns rt's alias support, false for a runtime or an older agent without it.
func networkAliaser(rt any) (docker.NetworkAliasRuntime, bool) {
	if a, ok := rt.(docker.NetworkAliasRuntime); ok {
		return a, true
	}
	if n, ok := rt.(docker.NodeNetworkAliasRuntime); ok && n.NodeNetworkAliasesSupported() {
		return &nodeAliaser{rt: n, read: make(map[string][]docker.ContainerNetworkDetail)}, true
	}
	return nil, false
}

// nodeAliaser is one operation's view of a remote node. It keeps what it read,
// so the networks and the aliases of a container cost one call to the agent.
type nodeAliaser struct {
	rt   docker.NodeNetworkAliasRuntime
	read map[string][]docker.ContainerNetworkDetail
}

func (n *nodeAliaser) networks(ctx context.Context, containerID string) ([]docker.ContainerNetworkDetail, error) {
	if got, ok := n.read[containerID]; ok {
		return got, nil
	}
	got, err := n.rt.NodeContainerNetworks(ctx, containerID)
	if err != nil {
		return nil, err
	}
	n.read[containerID] = got
	return got, nil
}

// NetworkAliases implements docker.NetworkAliasRuntime.
func (n *nodeAliaser) NetworkAliases(ctx context.Context, network, containerID string) ([]string, error) {
	networks, err := n.networks(ctx, containerID)
	if err != nil {
		return nil, err
	}
	for _, d := range networks {
		if d.Name == network {
			return d.Aliases, nil
		}
	}
	return nil, nil
}

// NetworkConnectAliased implements docker.NetworkAliasRuntime.
func (n *nodeAliaser) NetworkConnectAliased(ctx context.Context, network, containerID string, aliases []string) error {
	delete(n.read, containerID)
	return n.rt.NodeNetworkConnectAliased(ctx, network, containerID, aliases)
}

// withNetworks fills in the networks a remote node leaves out of cs. Without them
// every container there would look like it lost its app network.
func withNetworks(ctx context.Context, aliaser docker.NetworkAliasRuntime, cs docker.ContainerState) (docker.ContainerState, error) {
	n, ok := aliaser.(*nodeAliaser)
	if !ok {
		return cs, nil
	}
	networks, err := n.networks(ctx, cs.ID)
	if err != nil {
		return cs, fmt.Errorf("%w: networks of %q: %w", errNamesUnread, cs.Name, err)
	}
	cs.Networks = make([]docker.ContainerNetwork, 0, len(networks))
	for _, d := range networks {
		cs.Networks = append(cs.Networks, docker.ContainerNetwork{Name: d.Name, IPAddress: d.IP})
	}
	return cs, nil
}

// withholdNames takes the service names away from every running stale container
// kept past its drain, so internal calls only reach the current release. Docker
// cannot edit an endpoint's aliases, so the container is reconnected, which moves
// its published port: until settled, ingress may still dial it and it is left alone.
func (c *Controller) withholdNames(ctx context.Context, all, due []docker.ContainerState, targets []string, desired *store.DesiredService, settled bool) error {
	aliaser, ok := networkAliaser(c.runtime)
	if !ok || desired == nil || desired.AppID == "" {
		return nil
	}
	leaving := make(map[string]bool, len(due))
	for _, cs := range due {
		leaving[cs.ID] = true
	}
	network := NetworkName(c.networkPrefix, desired.AppID)
	var errs []error
	for _, cs := range c.filterStale(all, targets) {
		if !cs.Running || leaving[cs.ID] {
			continue
		}
		cs, err := withNetworks(ctx, aliaser, cs)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if onNetwork(cs, network) {
			current, err := aliaser.NetworkAliases(ctx, network, cs.ID)
			if err != nil {
				errs = append(errs, fmt.Errorf("read aliases of %q: %w", cs.Name, err))
				continue
			}
			if slices.Contains(current, heldReleaseAlias) || !slices.Contains(current, serviceAlias(desired)) {
				continue
			}
		} else if !c.lostAppNetwork(cs) {
			continue
		}
		if !settled {
			c.namesRequeue.Store(true)
			continue
		}
		// Compose aliases go first: the app network alias is what marks the release as held.
		if err := c.setUserNetworkNames(ctx, cs, desired, false); err != nil {
			errs = append(errs, err)
			continue
		}
		if err := c.reconnectAs(ctx, aliaser, network, cs, []string{heldReleaseAlias}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// settleNames makes sure target answers to its service names before it serves. It
// returns the state to go on with, nil when the container has to be created again.
func (c *Controller) settleNames(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService) (*docker.ContainerState, replicaOutcome, error) {
	serving := c.drain.isServing(c.serviceName, releaseOf(target))
	if _, ok := networkAliaser(c.runtime); !ok {
		if serving || c.releasedErr != nil {
			return state, replicaOutcome{}, nil
		}
		return c.recreateWithheld(ctx, target, state, desired)
	}
	restored, err := c.restoreNames(ctx, *state, desired)
	if serving && errors.Is(err, errNamesUnread) {
		// Not evaluated, not failed: the serving release keeps its names, and the next pass asks again.
		slog.Warn("reconcile: network names of the serving release not checked", slog.String("service", c.serviceName), slog.String("container", target), slog.String("error", err.Error()))
		return state, replicaOutcome{}, nil
	}
	if err != nil {
		return nil, replicaOutcome{reason: reasonNameRestoreFailed}, fmt.Errorf("restore network names of %q: %w", target, err)
	}
	if !restored {
		return state, replicaOutcome{}, nil
	}
	c.namesRequeue.Store(true)
	// The reconnect gave it a new published port.
	if state, err = c.runtime.InspectByName(ctx, target); err != nil {
		return nil, replicaOutcome{reason: "InspectFailed"}, fmt.Errorf("re-inspect %q after reconnecting it: %w", target, err)
	}
	return state, replicaOutcome{}, nil
}

// recreateWithheld removes a rollback target whose names were withheld on a node
// that can no longer give them back; a new container is created with them.
func (c *Controller) recreateWithheld(ctx context.Context, target string, state *docker.ContainerState, desired *store.DesiredService) (*docker.ContainerState, replicaOutcome, error) {
	failed := replicaOutcome{reason: reasonNameRestoreFailed}
	withheld, err := NameWithheld(ctx, c.runtime, desired.AppID, *state)
	if err != nil {
		return nil, failed, fmt.Errorf("restore network names of %q: %w", target, err)
	}
	if !withheld {
		return state, replicaOutcome{}, nil
	}
	if !c.imageLocal(ctx, desired.Image) {
		return nil, failed, fmt.Errorf("restore network names of %q: the node's agent cannot set them and image %q is gone, so the container was kept", target, desired.Image)
	}
	if state.Running {
		_ = c.stopContainer(ctx, state.ID)
	}
	if err := c.removeContainer(ctx, state.ID); err != nil {
		return nil, failed, fmt.Errorf("remove %q to give it its network names back: %w", target, err)
	}
	return nil, replicaOutcome{}, nil
}

// restoreNames gives a held release its service names back before it serves
// again, and reports whether it had to reconnect the container.
func (c *Controller) restoreNames(ctx context.Context, cs docker.ContainerState, desired *store.DesiredService) (bool, error) {
	aliaser, ok := networkAliaser(c.runtime)
	if !ok || desired.AppID == "" {
		return false, nil
	}
	cs, err := withNetworks(ctx, aliaser, cs)
	if err != nil {
		return false, err
	}
	network := NetworkName(c.networkPrefix, desired.AppID)
	if onNetwork(cs, network) {
		withheld, err := nameWithheld(ctx, aliaser, desired.AppID, cs)
		if err != nil || !withheld {
			return false, err
		}
	} else if !cs.Running || !c.lostAppNetwork(cs) {
		return false, nil
	}
	if err := c.ensureAppNetwork(ctx, desired); err != nil {
		return false, err
	}
	if err := c.setUserNetworkNames(ctx, cs, desired, true); err != nil {
		return false, err
	}
	return true, c.reconnectAs(ctx, aliaser, network, cs, append([]string{serviceAlias(desired)}, desired.InternalDNSNames...))
}

// coverNotReady keeps the last ready release reachable by name and by route
// while the current one is not ready.
func (c *Controller) coverNotReady(ctx context.Context, targets []string, desired *store.DesiredService, result *reconcile.Result) {
	c.drain.unsettle(c.serviceName)
	c.reviveLastReady(ctx, targets, desired)
	c.restoreFallbackNames(ctx, targets, desired)
	if c.namesRequeue.Swap(false) {
		// A key only requeue skips ingress, which has to follow the moved port.
		result.RequeueAfter, result.KeyOnly = aliasRestoreRequeue, false
	}
}

// restoreFallbackNames gives the newest running previous release, the one
// ingress falls back to, its names back. It is a no-op while they are in place.
func (c *Controller) restoreFallbackNames(ctx context.Context, targets []string, desired *store.DesiredService) {
	if _, ok := networkAliaser(c.runtime); !ok || desired.AppID == "" || len(targets) == 0 || desired.Suspended || desired.RunsToCompletion() {
		return
	}
	all, err := c.listPrefix(ctx, c.serviceName+"-")
	if err != nil {
		slog.Warn("reconcile: list previous releases to restore their names", slog.String("service", c.serviceName), slog.String("error", err.Error()))
		return
	}
	stale := c.filterStale(all, targets)
	_, created := releaseCreation(c.serviceName, all)
	fallback := newestRunningRelease(stale, created, releaseOf(targets[0]), c.drain.previous(c.serviceName))
	for _, cs := range stale {
		if fallback == "" || !cs.Running || releaseOf(cs.Name) != fallback {
			continue
		}
		restored, err := c.restoreNames(ctx, cs, desired)
		if err != nil {
			slog.Warn("reconcile: restore previous release names", slog.String("service", c.serviceName), slog.String("container", cs.Name), slog.String("error", err.Error()))
		}
		if restored {
			c.namesRequeue.Store(true)
		}
	}
}

func (c *Controller) reconnectAs(ctx context.Context, rt docker.NetworkAliasRuntime, network string, cs docker.ContainerState, aliases []string) error {
	defer c.invalidateSnapshot()
	if onNetwork(cs, network) {
		if err := c.runtime.NetworkDisconnect(ctx, network, cs.ID, true); err != nil {
			return fmt.Errorf("disconnect %q from %q to change its names: %w", cs.Name, network, err)
		}
	}
	if err := rt.NetworkConnectAliased(ctx, network, cs.ID, aliases); err != nil {
		return fmt.Errorf("reconnect %q to %q: %w", cs.Name, network, err)
	}
	return nil
}

func onNetwork(cs docker.ContainerState, network string) bool {
	return slices.ContainsFunc(cs.Networks, func(n docker.ContainerNetwork) bool { return n.Name == network })
}

// lostAppNetwork reports a container that an interrupted reconnect left without
// an app network. One on a Docker default network, or on another app's, was made that way.
func (c *Controller) lostAppNetwork(cs docker.ContainerState) bool {
	return !slices.ContainsFunc(cs.Networks, func(n docker.ContainerNetwork) bool {
		return n.Name == "bridge" || n.Name == "host" || n.Name == "none" || strings.HasPrefix(n.Name, NetworkName(c.networkPrefix, ""))
	})
}
