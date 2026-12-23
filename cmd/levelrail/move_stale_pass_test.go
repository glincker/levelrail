package main

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// oldNodeRuntime is an empty node that only notes which containers it was asked to create.
type oldNodeRuntime struct {
	docker.Runtime
	mu      sync.Mutex
	created []string
}

func (r *oldNodeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return nil, nil
}
func (r *oldNodeRuntime) ListByPrefix(context.Context, string) ([]docker.ContainerState, error) {
	return nil, nil
}
func (r *oldNodeRuntime) EnsureVolume(context.Context, string) error            { return nil }
func (r *oldNodeRuntime) EnsureNetwork(context.Context, string) (string, error) { return "net", nil }
func (r *oldNodeRuntime) RemoveNetwork(context.Context, string) error           { return nil }
func (r *oldNodeRuntime) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.created = append(r.created, spec.Name)
	return "", errors.New("recorded only")
}

// A pass lists its controllers while the move still holds the workload suspended on the source, then
// runs them after the move placed and resumed it elsewhere.
func TestPassListedBeforeAMoveNeverCreatesOnTheOldNode(t *testing.T) {
	ctx := context.Background()
	deps := spreadBootDeps(t)
	old := &oldNodeRuntime{}
	deps.runtime = old
	if err := errors.Join(
		deps.db.SaveDesiredService(ctx, store.DesiredService{Name: "web", Image: "img:1", Port: 80}),
		deps.db.UpdateServiceSuspended(ctx, "web", true),
		deps.db.SaveDesiredDatabase(ctx, store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7"}),
		deps.db.UpdateDatabaseSuspended(ctx, "cache", true),
	); err != nil {
		t.Fatal(err)
	}
	svcs, err := deps.db.ListDesiredServices(ctx)
	if err != nil {
		t.Fatal(err)
	}
	dbs, err := deps.db.ListDesiredDatabases(ctx)
	if err != nil {
		t.Fatal(err)
	}
	stale := []reconcile.Controller{appControllersFor(ctx, deps, svcs)[0], databaseControllersFor(ctx, deps, dbs)[0]}

	if err := errors.Join(
		deps.db.UpdateServiceNode(ctx, "web", "n2"),
		deps.db.UpdateServiceSuspended(ctx, "web", false),
		deps.db.UpdateDatabaseNode(ctx, "cache", "n2"),
		deps.db.UpdateDatabaseSuspended(ctx, "cache", false),
	); err != nil {
		t.Fatal(err)
	}
	for _, c := range stale {
		res, err := c.Reconcile(ctx)
		if err != nil || len(res.Conditions) != 0 {
			t.Errorf("%s: result %+v err %v, want no verdict from the old node", c.Name(), res, err)
		}
	}
	if len(old.created) != 0 {
		t.Fatalf("created on the old node after the move: %v", old.created)
	}
}
