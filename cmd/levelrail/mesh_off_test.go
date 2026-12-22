package main

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/store"
)

type chanMeshSink chan network.DeviceConfig

func (c chanMeshSink) ApplyMesh(_ context.Context, _ string, cfg network.DeviceConfig) (network.NodeIdentity, error) {
	c <- cfg
	return network.NodeIdentity{}, nil
}

func TestClearAgentMeshes(t *testing.T) {
	t.Setenv(network.EnvMeshEnabled, "")
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Now()
	if err := db.SetMeshSetting(ctx, false, "test", now); err != nil {
		t.Fatal(err)
	}
	if err := db.SaveNode(ctx, store.Node{ID: "early", Name: "early", Status: store.NodeStatusOnline, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}

	registry := agent.NewRegistry()
	registry.Register("early", agent.Local{})
	sink := make(chanMeshSink, 4)
	clearAgentMeshes(ctx, db, registry, sink, slog.New(slog.DiscardHandler))
	expect := func(id string) {
		t.Helper()
		select {
		case cfg := <-sink:
			if cfg.NodeID != id || len(cfg.Peers) != 0 || cfg.Address.IsValid() {
				t.Errorf("pushed %+v, want an empty config for %q", cfg.LogValue(), id)
			}
		case <-time.After(10 * time.Second):
			t.Fatalf("no empty config was pushed to %q", id)
		}
	}
	expect("early")
	registry.Register("late", agent.Local{})
	expect("late")
}

func TestMeshOffOnPurpose(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "mesh.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv(network.EnvMeshEnabled, "")
	if err := db.SetMeshSetting(ctx, true, "test", time.Now()); err != nil {
		t.Fatal(err)
	}
	if meshOffOnPurpose(ctx, db) {
		t.Error("a mesh turned on and waiting for a restart was read as off")
	}
	for v, want := range map[string]bool{"off": true, "1": false, "flase": false} {
		t.Setenv(network.EnvMeshEnabled, v)
		if got := meshOffOnPurpose(ctx, db); got != want {
			t.Errorf("%s=%q: off on purpose = %v, want %v", network.EnvMeshEnabled, v, got, want)
		}
	}
	t.Setenv(network.EnvMeshEnabled, "")
	_ = db.Close()
	if meshOffOnPurpose(ctx, db) {
		t.Error("an unreadable setting was read as off")
	}
}
