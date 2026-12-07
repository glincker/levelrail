package deploy

import (
	"testing"

	"github.com/glincker/levelrail/internal/spec"
)

func TestToServiceHealth_StartupAndTCP(t *testing.T) {
	h, err := toServiceHealth(spec.Health{Startup: &spec.Probe{TCP: true, Interval: "2s", Failures: 30}})
	if err != nil {
		t.Fatal(err)
	}
	if h.Startup == nil || !h.Startup.TCP || h.Startup.Failures != 30 || h.Startup.Kind() != "tcp" {
		t.Fatalf("startup = %+v", h.Startup)
	}
}

func TestToServiceResources_Requests(t *testing.T) {
	r, err := toServiceResources(spec.Resources{Memory: "512Mi", CPU: 1, Requests: &spec.ResourceRequests{Memory: "128Mi", CPU: 0.25}})
	if err != nil {
		t.Fatal(err)
	}
	if r.MemoryBytes != 512<<20 || r.RequestMemoryBytes != 128<<20 || r.RequestNanoCPUs != 250_000_000 {
		t.Fatalf("resources = %+v", r)
	}
	plain, err := toServiceResources(spec.Resources{Memory: "512Mi"})
	if err != nil || plain.RequestMemoryBytes != 0 || plain.RequestNanoCPUs != 0 {
		t.Fatalf("no requests block must leave requests zero: %+v, %v", plain, err)
	}
}
