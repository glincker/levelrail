package application

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func volumeDesired(vols []store.ServiceVolume) *store.DesiredService {
	return &store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Strategy: "blue-green", Replicas: 1, Volumes: vols}
}

func TestExclusiveData_StatelessKeepsOverlap(t *testing.T) {
	v1 := replicaContainerName("web", "img:v1", "", 0)
	rt := newFakeRuntime(0)
	rt.seed(v1, true)
	c := New("web", &fakeStore{svc: volumeDesired(nil)}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.overlapStarts == 0 {
		t.Fatal("stateless service started its new release after the old one stopped, want zero-downtime overlap")
	}
}

func TestExclusiveData_WritableVolumeStopsOldFirst(t *testing.T) {
	v1 := replicaContainerName("web", "img:v1", "", 0)
	v2 := replicaContainerName("web", "img:v2", "", 0)
	rt := newFakeRuntime(0)
	rt.seed(v1, true)
	c := New("web", &fakeStore{svc: volumeDesired([]store.ServiceVolume{{Name: "data", ContainerPath: "/data"}})}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.overlapStarts != 0 {
		t.Fatalf("overlapStarts = %d, want the old release stopped before the new one starts", rt.overlapStarts)
	}
	if cs := rt.containers[v2]; cs == nil || !cs.Running {
		t.Fatalf("new release = %+v, want running", cs)
	}
}

func TestExclusiveData_ReadOnlyVolumeKeepsOverlap(t *testing.T) {
	v1 := replicaContainerName("web", "img:v1", "", 0)
	rt := newFakeRuntime(0)
	rt.seed(v1, true)
	c := New("web", &fakeStore{svc: volumeDesired([]store.ServiceVolume{{Name: "cfg", ContainerPath: "/cfg", ReadOnly: true}})}, rt)
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if rt.overlapStarts == 0 {
		t.Fatal("read-only volume forced stop-first, want overlap")
	}
}

func TestExclusiveData_FailedStartRestartsStoppedOld(t *testing.T) {
	v1 := replicaContainerName("web", "img:v1", "", 0)
	rt := newFakeRuntime(0)
	rt.seed(v1, true)
	rt.createErr = errors.New("pull denied")
	c := New("web", &fakeStore{svc: volumeDesired([]store.ServiceVolume{{Name: "data", ContainerPath: "/data"}})}, rt)
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the create failure")
	}
	if cs := rt.containers[v1]; cs == nil || !cs.Running {
		t.Fatalf("old release = %+v, want restarted after the failed handoff", cs)
	}
}
