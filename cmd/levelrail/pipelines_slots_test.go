package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/build"
	"github.com/glincker/levelrail/internal/pipeline"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

func slotSettings(t *testing.T, shared bool) *runtimesettings.Service {
	t.Helper()
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	rs := runtimesettings.New(db, func(string) (string, bool) { return "", false })
	val := json.RawMessage(`false`)
	if shared {
		val = json.RawMessage(`true`)
	}
	if _, err := rs.Set(ctx, runtimesettings.KeyPipelinePlacementSharedSlots, val, "root"); err != nil {
		t.Fatal(err)
	}
	return rs
}

func TestPipelineSlots_SharedUsesBuildLoadNotOwnCounts(t *testing.T) {
	rs := slotSettings(t, true)
	nodes := []build.NodeInfo{{ID: "n1"}, {ID: "n2"}}
	loads := func() []build.NodeLoad { return []build.NodeLoad{{Node: "n1", Running: 3, Waiting: 1, Limit: 4}} }
	req := pipeline.PlacementRequest{Active: map[string]int{"n2": 2}}
	got := pipelineSlots(context.Background(), nodes, req, rs, loads, func(context.Context) int { return 2 })
	if got[0].SlotsUsed != 3 || got[0].SlotsTotal != 4 || got[0].Waiting != 1 {
		t.Errorf("n1 = %+v, want build usage 3 of 4 with 1 waiting", got[0])
	}
	if got[1].SlotsUsed != 0 || got[1].SlotsTotal != 2 {
		t.Errorf("n2 = %+v, want the engine's own count ignored and default total 2", got[1])
	}
}

func TestPipelineSlots_SeparateCountsOnlyOwnJobs(t *testing.T) {
	rs := slotSettings(t, false)
	nodes := []build.NodeInfo{{ID: "n1"}, {ID: "n2"}}
	called := false
	loads := func() []build.NodeLoad { called = true; return []build.NodeLoad{{Node: "n1", Running: 9, Limit: 9}} }
	req := pipeline.PlacementRequest{Active: map[string]int{"n2": 2}}
	got := pipelineSlots(context.Background(), nodes, req, rs, loads, func(context.Context) int { return 5 })
	if called {
		t.Error("separate mode read the shared build load")
	}
	if got[0].SlotsUsed != 0 || got[0].SlotsTotal != 5 {
		t.Errorf("n1 = %+v, want idle with 5 slots", got[0])
	}
	if got[1].SlotsUsed != 2 || got[1].SlotsTotal != 5 {
		t.Errorf("n2 = %+v, want 2 of 5 from own jobs", got[1])
	}
}

func TestPipelineSlots_NilLoadsAndSlotsMeanUnknown(t *testing.T) {
	rs := slotSettings(t, true)
	got := pipelineSlots(context.Background(), []build.NodeInfo{{ID: "n1"}}, pipeline.PlacementRequest{}, rs, nil, nil)
	if got[0].SlotsUsed != 0 || got[0].SlotsTotal != 0 {
		t.Errorf("n1 = %+v, want zero usage and unknown total", got[0])
	}
}

func TestPipelinePlacer_ServicesOnControlPlaneWaitForASlot(t *testing.T) {
	ctx := t.Context()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), "state.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	place := pipelinePlacer(db, agent.NewRegistry(), nil, slotSettings(t, false), nil, func(context.Context) int { return 1 })
	var wait *pipeline.WaitError
	if _, err := place(ctx, pipeline.PlacementRequest{Services: true, Active: map[string]int{"": 1}}); !errors.As(err, &wait) {
		t.Errorf("full control plane: err = %v, want a wait", err)
	}
	if got, err := place(ctx, pipeline.PlacementRequest{Services: true}); err != nil || got.NodeID != "" {
		t.Errorf("free control plane: %+v, %v", got, err)
	}
}
