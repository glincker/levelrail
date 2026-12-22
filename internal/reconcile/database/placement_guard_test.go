package database

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// slowPullRuntime lands a move inside Create, where Docker pulls the image.
type slowPullRuntime struct {
	*fakeRuntime
	land    func()
	started int
}

func (r *slowPullRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	r.land()
	return r.fakeRuntime.Create(ctx, spec)
}

func (r *slowPullRuntime) Start(ctx context.Context, id string) error {
	r.started++
	return r.fakeRuntime.Start(ctx, id)
}

func TestContainerIsRemovedUnstartedWhenTheDatabaseMovedDuringThePull(t *testing.T) {
	began := store.DesiredDatabase{Name: "cache", Engine: store.EngineRedis, Version: "7", NodeID: "n1"}
	after := began
	after.NodeID = "n2"
	st := &fakeStore{db: &began}
	rt := &slowPullRuntime{fakeRuntime: newFakeRuntime(), land: func() { st.db = &after }}
	res, err := New("cache", st, rt, WithHomeNode("n1")).Reconcile(context.Background())
	if err != nil || len(res.Conditions) != 0 {
		t.Fatalf("result %+v err %v, want no verdict", res, err)
	}
	if rt.createCalls != 1 || rt.started != 0 || len(rt.containers) != 0 {
		t.Fatalf("creates %d starts %d left %d, want one create, no start, nothing left", rt.createCalls, rt.started, len(rt.containers))
	}
	if !rt.volumes[dataVolumeName("cache")] {
		t.Fatal("the data volume must stay")
	}
}
