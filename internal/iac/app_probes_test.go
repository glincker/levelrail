package iac

import (
	"reflect"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

func TestHealthStartupAndTCPRoundTrip(t *testing.T) {
	in := &store.ServiceHealth{
		Startup:  &store.ServiceProbe{TCP: true, Interval: 2 * time.Second, Failures: 30},
		Liveness: &store.ServiceProbe{Path: "/live"},
	}
	got := healthToStore(healthFromStore(in))
	if !reflect.DeepEqual(got, in) {
		t.Fatalf("round trip = %+v, want %+v", got, in)
	}
}

func TestResourceRequestsRoundTrip(t *testing.T) {
	in := &store.ServiceResources{MemoryBytes: 512 << 20, NanoCPUs: 1e9, RequestMemoryBytes: 128 << 20, RequestNanoCPUs: 250_000_000}
	got := resourcesToStore(resourcesFromStore(in))
	if got.RequestMemoryBytes != in.RequestMemoryBytes || got.RequestNanoCPUs != in.RequestNanoCPUs || got.MemoryBytes != in.MemoryBytes {
		t.Fatalf("round trip = %+v, want %+v", got, in)
	}
	if plain := resourcesFromStore(&store.ServiceResources{MemoryBytes: 512 << 20}); plain.Requests != (requestFields{}) {
		t.Fatalf("no requests must stay empty: %+v", plain.Requests)
	}
}
