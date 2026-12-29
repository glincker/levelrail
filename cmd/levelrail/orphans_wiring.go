package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/janitor"
	"github.com/glincker/levelrail/internal/orphans"
	"github.com/glincker/levelrail/internal/reconcile/tailscale"
	"github.com/glincker/levelrail/internal/store"
)

// baseVariables come from almost every image and are never entered by a person.
var baseVariables = map[string]bool{"PATH": true, "HOME": true, "HOSTNAME": true}

// localVariableNames lists variable names by container ID. The Docker client never hands out values.
func localVariableNames(local *docker.Client) func(context.Context) (map[string][]string, error) {
	return func(ctx context.Context) (map[string][]string, error) {
		hosts, err := local.InspectHostContainers(ctx, func(_, _ string) bool { return true })
		if err != nil {
			return nil, err
		}
		out := make(map[string][]string, len(hosts))
		for _, h := range hosts {
			for _, e := range h.Env {
				if !baseVariables[e.Name] {
					out[h.ID] = append(out[h.ID], e.Name)
				}
			}
		}
		return out, nil
	}
}

// newOrphanReaper builds the reaper shared by the reconcile loop and the API.
// Remote nodes are scanned for containers through their agents; volumes are
// only scanned on the control plane's own node.
func newOrphanReaper(db *store.DB, local *docker.Client, registry *agent.Registry, localNodeID, instanceID, prefix string, logger *slog.Logger) *orphans.Reaper {
	normalize := func(id string) string {
		if id == "" || id == localNodeID {
			return ""
		}
		return id
	}
	return orphans.New(orphans.Deps{
		Store: db,
		NodeIDs: func(ctx context.Context) ([]string, error) {
			nodes, err := db.ListNodes(ctx)
			if err != nil {
				return nil, fmt.Errorf("list nodes: %w", err)
			}
			ids := []string{""}
			for _, n := range nodes {
				if normalize(n.ID) != "" {
					ids = append(ids, n.ID)
				}
			}
			return ids, nil
		},
		NormNode: normalize,
		Resolve: func(nodeID string) (docker.Runtime, error) {
			return resolveNodeTransport(local, registry, nodeID)
		},
		Volumes:     local,
		Certs:       db,
		ServedHosts: db.ServedHosts,
		KeepVolumes: func(ctx context.Context) ([]string, error) {
			keep, err := tailscale.DesiredVolumes(ctx, db, prefix)
			if err != nil {
				return nil, err
			}
			// A cut off restore may still need the copy made before it.
			copies, err := backup.UnfinishedRestorePatterns(ctx, db)
			return append(keep, copies...), err
		},
		VolumeKept: func(ctx context.Context) (func(string) bool, error) {
			policy, err := janitor.LoadPolicy(ctx, db)
			if err != nil {
				return nil, err
			}
			return policy.KeepsVolume, nil
		},
		Hold:       orphans.NewHoldStore(dataDirFromEnv()),
		EnvNames:   localVariableNames(local),
		EndedMoves: db.ListRestoreEndedMoves,
		InstanceID: instanceID,
		Config:     orphans.ConfigFromEnv(os.LookupEnv),
		Logger:     logger,
	})
}
