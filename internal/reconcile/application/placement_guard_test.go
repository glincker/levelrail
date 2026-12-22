package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

// movingRuntime lands a move or a stop while the pass is still preparing its create.
type movingRuntime struct {
	*fakeRuntime
	land func()
}

func (r *movingRuntime) EnsureVolume(ctx context.Context, name string) error {
	r.land()
	return r.fakeRuntime.EnsureVolume(ctx, name)
}

func TestCreateIsRefusedWhenTheServiceMovedOrStoppedMidPass(t *testing.T) {
	for name, change := range map[string]func(*store.DesiredService){
		"moved":   func(s *store.DesiredService) { s.NodeID = "n2" },
		"stopped": func(s *store.DesiredService) { s.Suspended = true },
	} {
		t.Run(name, func(t *testing.T) {
			began := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, NodeID: "n1", Volumes: []store.ServiceVolume{{Name: "data", ContainerPath: "/data"}}}
			after := began
			change(&after)
			st := &fakeStore{svc: &began}
			rt := &movingRuntime{fakeRuntime: newFakeRuntime(0), land: func() { st.svc = &after }}
			res, _ := New("web", st, rt, WithHomeNode("n1")).Reconcile(context.Background())
			if rt.createCalls != 0 {
				t.Fatalf("createCalls = %d, want 0", rt.createCalls)
			}
			if len(res.Conditions) != 0 {
				t.Fatalf("conditions = %+v, want no verdict", res.Conditions)
			}
		})
	}
}

// slowPullRuntime lands a change inside Create, where Docker pulls the image.
type slowPullRuntime struct {
	*fakeRuntime
	land func()
}

func (r *slowPullRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	r.land()
	return r.fakeRuntime.Create(ctx, spec)
}

func TestContainerIsRemovedUnstartedWhenTheServiceMovedDuringThePull(t *testing.T) {
	began := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, NodeID: "n1"}
	after := began
	after.NodeID = "n2"
	st := &fakeStore{svc: &began}
	rt := &slowPullRuntime{fakeRuntime: newFakeRuntime(0), land: func() { st.svc = &after }}
	res, err := New("web", st, rt, WithHomeNode("n1")).Reconcile(context.Background())
	if err != nil || len(res.Conditions) != 0 {
		t.Fatalf("result %+v err %v, want no verdict", res, err)
	}
	if rt.createCalls != 1 || rt.startCalls != 0 || len(rt.names()) != 0 {
		t.Fatalf("creates %d starts %d left %v, want one create, no start, nothing left", rt.createCalls, rt.startCalls, rt.names())
	}
}
