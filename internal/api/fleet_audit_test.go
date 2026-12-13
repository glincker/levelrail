package api

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestFleetAudit(t *testing.T) {
	p := func(n int) *int { return &n }
	svcs := []store.DesiredService{
		{Name: "a", Image: "nginx:1.27", HostPort: p(8080), Port: 80, Resources: &store.ServiceResources{MemoryBytes: 1}, Health: &store.ServiceHealth{Readiness: &store.ServiceProbe{}}},
		{Name: "b", Image: "redis", HostPort: p(8080), Port: 6379},
		{Name: "c", Image: "reg.local:5000/app:latest"},
		{Name: "d", Image: "reg.local:5000/app:v1"},
	}
	got := buildFleetAudit(svcs)
	if len(got.HostPorts) != 2 || !got.HostPorts[0].Conflict || !got.HostPorts[1].Conflict {
		t.Fatalf("ports = %+v, want two conflicting rows", got.HostPorts)
	}
	if len(got.NoMemoryLimit) != 3 || len(got.NoHealthCheck) != 3 {
		t.Fatalf("limits %v health %v", got.NoMemoryLimit, got.NoHealthCheck)
	}
	if len(got.SingleReplica) != 4 {
		t.Fatalf("single replica = %v, want all four", got.SingleReplica)
	}
	if len(got.FloatingTag) != 2 || got.FloatingTag[0] != "b" || got.FloatingTag[1] != "c" {
		t.Fatalf("floating = %v, want b and c", got.FloatingTag)
	}
}
