package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestComposeResizedRestoresFileValues(t *testing.T) {
	file := store.DesiredService{Replicas: 1, Resources: &store.ServiceResources{MemoryBytes: 256 << 20}}
	running := store.DesiredService{Replicas: 3, Resources: &store.ServiceResources{MemoryBytes: 1 << 30}}
	prev := store.ComposeServiceOverride{MemoryBytes: 1 << 30, Replicas: 3}

	got := composeResized(running, file, prev, store.ComposeServiceOverride{NanoCPUs: 2e9})
	if got.Replicas != 1 || got.Resources.MemoryBytes != 256<<20 || got.Resources.NanoCPUs != 2e9 {
		t.Fatalf("got replicas %d resources %+v", got.Replicas, got.Resources)
	}
	if running.Resources.MemoryBytes != 1<<30 {
		t.Fatal("the running row was mutated")
	}
}
