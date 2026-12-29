package database

import (
	"context"
	"errors"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestController_Reconcile_StoppedContainerTakesNewPublicPort(t *testing.T) {
	rt := newFakeRuntime()
	rt.startErr = errors.New("port is already allocated")
	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16379,
	}
	c := New("main", &fakeStore{db: desired}, rt)

	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the start failure")
	}

	rt.startErr = nil
	desired.PublicPort = 16380
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatalf("Reconcile() error = %v", err)
	}
	if got := rt.lastCreateSpec.Ports; len(got) != 1 || got[0].HostPort != 16380 {
		t.Errorf("created ContainerSpec.Ports = %+v, want host port 16380", got)
	}
}

func TestController_Reconcile_UnlabelledStoppedContainerRebuiltOnTakenPort(t *testing.T) {
	rt := newFakeRuntime()
	rt.seed(containerName("main"), "redis:7", false)
	rt.startErr = errors.New("port is already allocated")
	desired := &store.DesiredDatabase{
		Name: "main", Engine: store.EngineRedis, Version: "7",
		PubliclyAccessible: true, PublicPort: 16380,
	}
	c := New("main", &fakeStore{db: desired}, rt)

	// The fake refuses every start, so the rebuilt container fails too.
	if _, err := c.Reconcile(context.Background()); err == nil {
		t.Fatal("Reconcile() error = nil, want the start failure")
	}
	if got := rt.lastCreateSpec.Ports; len(got) != 1 || got[0].HostPort != 16380 {
		t.Errorf("created ContainerSpec.Ports = %+v, want host port 16380", got)
	}
}
