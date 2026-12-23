package main

// Agents restore their last mesh config from disk, so a control plane with the mesh off must clear it.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/profile"
	"github.com/glincker/levelrail/internal/store"
)

// meshOffOnPurpose is false when the setting cannot be read or is not recognised:
// a database error or a typo must not cut a working fleet.
func meshOffOnPurpose(ctx context.Context, db *store.DB) bool {
	// ref: 9ad925259b44
	if v := os.Getenv(network.EnvMeshEnabled); strings.TrimSpace(v) != "" {
		on, known := network.ParseEnabled(v)
		return known && !on
	}
	saved, err := db.GetMeshSetting(ctx)
	if err != nil {
		return false
	}
	on, _ := network.ResolveEnabledWithProfile(os.LookupEnv, saved.Enabled, saved.Set, profile.For(profile.Active()).Mesh)
	return !on
}

// clearAgentMeshes pushes an empty config to every agent, now and on each later connect,
// so no agent keeps or restores the key of a node that was removed while the mesh was off.
func clearAgentMeshes(ctx context.Context, db *store.DB, registry *agent.Registry, sink network.ConfigSink, logger *slog.Logger) {
	clearNode := func(nodeID string) {
		// Also fires on disconnect, when there is no session to push to.
		if _, err := registry.Get(nodeID); err != nil {
			return
		}
		// Read per connect: the mesh may have been turned on and be waiting for a restart.
		if !meshOffOnPurpose(ctx, db) {
			return
		}
		_, err := sink.ApplyMesh(ctx, nodeID, network.DeviceConfig{NodeID: nodeID})
		switch {
		case err == nil:
			logger.Info("mesh is off, cleared the node's mesh peers", slog.String("node_id", nodeID))
		case errors.Is(err, agent.ErrMeshUnavailable), strings.Contains(err.Error(), agent.ErrMeshUnavailable.Error()):
			// The agent has no mesh either; the reason crosses the wire as text.
		default:
			logger.Warn("mesh is off but the node's mesh peers were not cleared, retrying when it reconnects",
				slog.String("node_id", nodeID), slog.String("error", err.Error()))
		}
	}
	// Hook first, then sweep: agents may have connected before this ran.
	registry.SetChangeHook(func(nodeID string) { go clearNode(nodeID) })
	nodes, err := db.ListNodes(ctx)
	if err != nil {
		logger.Warn("could not list nodes to clear their mesh peers", slog.String("error", err.Error()))
		return
	}
	for _, n := range nodes {
		go clearNode(n.ID)
	}
}
