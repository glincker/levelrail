package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// Stands in for a remote node's agent.Transport; only the methods telemetryTargets and multiNodeStatsSource call are implemented.
type fakeNodeTransport struct {
	fakeInspectRuntime
	statsCalls []string
	names      []string
}

func (f *fakeNodeTransport) ListByPrefix(_ context.Context, prefix string) ([]docker.ContainerState, error) {
	var out []docker.ContainerState
	for _, n := range f.names {
		if strings.HasPrefix(n, prefix) {
			out = append(out, docker.ContainerState{ID: "remote-container", Name: n, Running: true})
		}
	}
	return out, nil
}

func (f *fakeNodeTransport) Stats(_ context.Context, containerID string) (docker.ContainerStats, error) { //nolint:unparam // docker.StatsInspector's signature, not this fake's choice
	f.statsCalls = append(f.statsCalls, containerID)
	return docker.ContainerStats{MemoryUsageBytes: 999}, nil
}

// A service placed on a remote node is discovered through that node's Transport, not the local Docker client.
func TestTelemetryTargets_RemoteService_RoutesThroughRegisteredAgent(t *testing.T) {
	db := openCredentialsTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("seed service web: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "web", "node-2"); err != nil {
		t.Fatalf("place web on node-2: %v", err)
	}

	remote := &fakeNodeTransport{names: []string{"web-abc12345"}}
	registry := agent.NewRegistry()
	registry.Register("node-2", remote)

	local := &fakeInspectRuntime{} // never used: web is placed on node-2, not local

	targetsFunc := telemetryTargets(db, local, registry, nil, slog.Default())
	targets, err := targetsFunc(ctx)
	if err != nil {
		t.Fatalf("telemetryTargets() error = %v", err)
	}
	if len(targets) != 1 {
		t.Fatalf("targets = %+v, want exactly 1 (web's remote container)", targets)
	}
	got := targets[0]
	if got.ResourceID != "service:web" || got.ContainerID != "remote-container" || got.NodeID != "node-2" {
		t.Errorf("targets[0] = %+v, want ResourceID=service:web ContainerID=remote-container NodeID=node-2", got)
	}

	source := &multiNodeStatsSource{local: local, registry: registry}
	stats, err := source.Stats(ctx, got.NodeID, got.ContainerID)
	if err != nil {
		t.Fatalf("multiNodeStatsSource.Stats() error = %v", err)
	}
	if stats.MemoryUsageBytes != 999 {
		t.Errorf("Stats() = %+v, want the remote node's own sample (999), not a local one", stats)
	}
	if len(remote.statsCalls) != 1 || remote.statsCalls[0] != "remote-container" {
		t.Errorf("remote.statsCalls = %+v, want exactly one call for remote-container", remote.statsCalls)
	}
}

// A service on an unreachable node must not block other services' metrics for this tick.
func TestTelemetryTargets_DisconnectedRemoteNode_SkipsServiceNotWholeTick(t *testing.T) {
	db := openCredentialsTestDB(t)
	ctx := context.Background()

	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "offline", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("seed service offline: %v", err)
	}
	if err := db.UpdateServiceNode(ctx, "offline", "node-unreachable"); err != nil {
		t.Fatalf("place offline on node-unreachable: %v", err)
	}
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "local", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("seed service local: %v", err)
	}

	local := &fakeNodeTransport{names: []string{"local-abc12345"}}
	registry := agent.NewRegistry() // node-unreachable deliberately never registered

	targetsFunc := telemetryTargets(db, local, registry, nil, slog.Default())
	targets, err := targetsFunc(ctx)
	if err != nil {
		t.Fatalf("telemetryTargets() error = %v, want the unreachable node's error swallowed, not propagated", err)
	}
	if len(targets) != 1 || targets[0].ResourceID != "service:local" {
		t.Errorf("targets = %+v, want exactly local's container, offline's skipped", targets)
	}
}

// Service web must not claim web-api's containers through the shared name prefix.
func TestTelemetryTargets_AnchoredMatch_SkipsPrefixSibling(t *testing.T) {
	db := openCredentialsTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("seed service web: %v", err)
	}
	local := &fakeNodeTransport{names: []string{"web-01234567", "web-01234567-r1", "web-api-01234567"}}

	targets, err := telemetryTargets(db, local, agent.NewRegistry(), nil, slog.Default())(ctx)
	if err != nil {
		t.Fatalf("telemetryTargets() error = %v", err)
	}
	if len(targets) != 2 {
		t.Errorf("targets = %+v, want web's replica 0 and 1 only", targets)
	}
}

// Workers are logged with their app; release, init and a look alike app's containers are not.
func TestLogTargets_IncludesWorkers(t *testing.T) {
	db := openCredentialsTestDB(t)
	ctx := context.Background()
	if err := db.SaveDesiredService(ctx, store.DesiredService{Name: "shop", Image: "img:v1", Port: 80}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	local := &fakeInspectRuntime{byName: map[string]*docker.ContainerState{}}
	for _, n := range []string{"shop-abc12345", "shop_p_mail-queue-abc12345-r1", "shop_p_release", "shop_p_init-seed", "shop-api-abc12345", "shop-api_p_worker-abc12345"} {
		local.byName[n] = &docker.ContainerState{ID: n, Running: true}
	}
	targets, err := logTargets(db, local, agent.NewRegistry(), nil, slog.Default())(ctx)
	if err != nil {
		t.Fatalf("logTargets: %v", err)
	}
	got := map[string]bool{}
	for _, tg := range targets {
		got[tg.ContainerID] = tg.ResourceID == "service:shop"
	}
	if len(got) != 2 || !got["shop-abc12345"] || !got["shop_p_mail-queue-abc12345-r1"] {
		t.Fatalf("targets = %+v, want shop's web and worker", targets)
	}
	samples, err := telemetryTargets(db, local, agent.NewRegistry(), nil, slog.Default())(ctx)
	if err != nil || len(samples) != 1 || samples[0].ContainerID != "shop-abc12345" {
		t.Fatalf("metric targets = %+v, %v, want web only", samples, err)
	}
}
