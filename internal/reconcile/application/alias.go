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

// ServiceAlias is the name sibling containers on desired's per-app network
// reach it by.
func ServiceAlias(desired *store.DesiredService) string { return serviceAlias(desired) }

// NameWithheld reports whether cs is a held release that no longer answers to
// its service names. A rollback gives them back, which reconnects cs and moves
// its published port, so traffic should not reach cs before that.
func NameWithheld(ctx context.Context, rt any, appID string, cs docker.ContainerState) (bool, error) {
	aliaser, ok := rt.(docker.NetworkAliasRuntime)
	if !ok || appID == "" {
		return false, nil
	}
	i := slices.IndexFunc(cs.Networks, func(n docker.ContainerNetwork) bool { return strings.HasSuffix(n.Name, appNetworkInfix+appID) })
	if i < 0 {
		return false, nil
	}
	aliases, err := aliaser.NetworkAliases(ctx, cs.Networks[i].Name, cs.ID)
	if err != nil {
		return false, fmt.Errorf("read aliases of %q: %w", cs.Name, err)
	}
	return slices.Contains(aliases, heldReleaseAlias), nil
}

// withholdNames takes the service names away from every running stale container
// kept past its drain, so internal calls only reach the current release. Docker
// cannot edit an endpoint's aliases, so the container is reconnected, which moves
// its published port: until settled, ingress may still dial it and it is left alone.
func (c *Controller) withholdNames(ctx context.Context, all, due []docker.ContainerState, targets []string, desired *store.DesiredService, settled bool) error {
	aliaser, ok := c.runtime.(docker.NetworkAliasRuntime)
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
		if err := c.reconnectAs(ctx, aliaser, network, cs, []string{heldReleaseAlias}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// restoreNames gives a held release its service names back before it serves
// again, and reports whether it had to reconnect the container.
func (c *Controller) restoreNames(ctx context.Context, cs docker.ContainerState, desired *store.DesiredService) (bool, error) {
	aliaser, ok := c.runtime.(docker.NetworkAliasRuntime)
	if !ok || desired.AppID == "" {
		return false, nil
	}
	network := NetworkName(c.networkPrefix, desired.AppID)
	if onNetwork(cs, network) {
		withheld, err := NameWithheld(ctx, c.runtime, desired.AppID, cs)
		if err != nil || !withheld {
			return false, err
		}
	} else if !cs.Running || !c.lostAppNetwork(cs) {
		return false, nil
	}
	if err := c.ensureAppNetwork(ctx, desired); err != nil {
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
	if _, ok := c.runtime.(docker.NetworkAliasRuntime); !ok || desired.AppID == "" || len(targets) == 0 || desired.Suspended || desired.RunsToCompletion() {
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
