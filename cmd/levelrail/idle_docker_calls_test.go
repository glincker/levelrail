package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// countingRuntime counts the daemon reads the idle collectors make.
type countingRuntime struct {
	fakeInspectRuntime
	lists, inspects, volumeReports int
}

func (c *countingRuntime) ListByPrefix(ctx context.Context, p string) ([]docker.ContainerState, error) {
	c.lists++
	return c.fakeInspectRuntime.ListByPrefix(ctx, p)
}

func (c *countingRuntime) InspectByName(ctx context.Context, n string) (*docker.ContainerState, error) {
	c.inspects++
	return c.fakeInspectRuntime.InspectByName(ctx, n)
}

func (c *countingRuntime) ListNamedVolumes(context.Context) ([]docker.NamedVolume, error) {
	c.volumeReports++
	return nil, nil
}

// One idle hour with 20 apps and 5 databases: at most one listing per collector pass and no inspects.
func TestIdleHourDockerCalls(t *testing.T) {
	const apps, databases = 20, 5
	db := openCredentialsTestDB(t)
	ctx := context.Background()
	rt := &countingRuntime{fakeInspectRuntime: fakeInspectRuntime{byName: map[string]*docker.ContainerState{}}}
	for i := range apps {
		name := fmt.Sprintf("app%02d", i)
		if err := db.SaveDesiredService(ctx, store.DesiredService{Name: name, Image: "nginx", Port: 80}); err != nil {
			t.Fatal(err)
		}
		cn := name + "-" + strings.Repeat("a", 8)
		rt.byName[cn] = &docker.ContainerState{ID: cn, Running: true}
	}
	for i := range databases {
		name := fmt.Sprintf("db%d", i)
		if err := db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: name, Engine: store.EnginePostgres, Version: "16"}); err != nil {
			t.Fatal(err)
		}
		rt.byName["db-"+name] = &docker.ContainerState{ID: "c-" + name, Running: true}
	}
	if err := db.UpdateServiceSuspended(ctx, "app00", true); err != nil {
		t.Fatal(err)
	}
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	volumes := &volumeUsage{node: volumeNodes{local: rt, dataRoot: t.TempDir()}.read, services: db, logger: logger}

	// Passes per idle hour: stats at the 1m idle interval, logs every 30s, database stats every 2m.
	stats := telemetryTargets(db, rt, agent.NewRegistry(), nil, logger)
	for range int(time.Hour / metricsIdleInterval) {
		got, err := stats(ctx)
		if err != nil || len(got) < apps-1 {
			t.Fatalf("stats targets = %d, %v", len(got), err)
		}
	}
	logs := logTargets(db, rt, agent.NewRegistry(), nil, logger)
	for range int(time.Hour / logTargetsResyncInterval) {
		if _, err := logs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for range int(time.Hour / (2 * time.Minute)) {
		got, err := (dbStatsSource{db: db, runtime: rt, logger: logger}).RunningDatabases(ctx)
		if err != nil || len(got) != databases {
			t.Fatalf("db stats targets = %d, %v", len(got), err)
		}
	}
	// No app declares a volume, so the sampler never asks the daemon.
	if _, err := volumes.sampleIfAny(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}

	t.Logf("idle hour: lists=%d inspects=%d volume reports=%d", rt.lists, rt.inspects, rt.volumeReports)
	if rt.inspects != 0 || rt.volumeReports != 0 {
		t.Errorf("inspects = %d, volume reports = %d, want 0", rt.inspects, rt.volumeReports)
	}
	if want := 60 + 120 + 30; rt.lists > want {
		t.Errorf("lists = %d, want at most %d", rt.lists, want)
	}
}
