package api

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

const (
	patchPhaseUpdating      = "updating"
	patchPhaseWaitingServer = "waiting-for-server"
	patchPhaseWaitingApps   = "waiting-for-apps"
)

// patchHealthyApps splits the apps placed on the server into healthy now and already down. Asleep apps are neither.
func (rt *Router) patchHealthyApps(ctx context.Context, nodeID string) (healthy, down []string, err error) {
	// ref: a6464891d8fa
	states, err := rt.patchAppStates(ctx, nodeID)
	if err != nil {
		return nil, nil, fmt.Errorf("app health is unknown, so the server was not updated: %w", err)
	}
	for name, bucket := range states {
		switch bucket {
		case appBucketRunning:
			healthy = append(healthy, name)
		case appBucketAsleep:
		default:
			down = append(down, name)
		}
	}
	slices.Sort(healthy)
	slices.Sort(down)
	return healthy, down, nil
}

func (rt *Router) patchAppStates(ctx context.Context, nodeID string) (map[string]string, error) {
	if rt.apps == nil {
		return map[string]string{}, nil
	}
	keys := []string{nodeID}
	if rt.isLocalGuardNode(nodeID) {
		keys = []string{""}
		if rt.localNodeID != "" {
			keys = append(keys, rt.localNodeID)
		}
	}
	var all []store.DesiredService
	for _, k := range keys {
		svcs, err := rt.apps.ListDesiredServicesByNode(ctx, k)
		if err != nil {
			return nil, fmt.Errorf("list apps on the server: %w", err)
		}
		all = append(all, svcs...)
	}
	if len(all) == 0 {
		return map[string]string{}, nil
	}
	return rt.appStatusBuckets(ctx, all)
}

// waitPatchApps returns once every app in before is healthy again. It waits out a settle
// period first, because stored conditions can still describe the server before the update.
func (rt *Router) waitPatchApps(ctx context.Context, p *nodePatcher, nodeID string, before []string) error {
	if len(before) == 0 {
		return nil
	}
	settle := rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNodesPatchAppsSettle)
	wait := max(rt.runtimeSettings.Duration(ctx, runtimesettings.KeyNodesPatchAppsWait), 2*settle)
	start := time.Now()
	tick := time.NewTicker(p.pollInterval(ctx, rt))
	defer tick.Stop()
	for {
		states, err := rt.patchAppStates(ctx, nodeID)
		var down []string
		for _, name := range before {
			if states[name] != appBucketRunning && states[name] != appBucketAsleep {
				down = append(down, name)
			}
		}
		elapsed := time.Since(start)
		if err == nil && len(down) == 0 && elapsed >= settle {
			return nil
		}
		if elapsed >= wait {
			if err != nil {
				return fmt.Errorf("app health is unknown after the update: %w", err)
			}
			return errors.New("apps did not become healthy again: " + strings.Join(down, ", "))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-tick.C:
		}
	}
}
