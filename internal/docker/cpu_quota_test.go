package docker

import (
	"context"
	"testing"

	"github.com/docker/docker/api/types/container"
)

func TestWeightCPULimit(t *testing.T) {
	tests := []struct {
		name       string
		state      int32
		in         container.Resources
		wantNano   int64
		wantShares int64
	}{
		{"quota supported keeps the cap", quotaSupported, container.Resources{NanoCPUs: 5e8}, 5e8, 0},
		{"unknown host keeps the cap", quotaUnknown, container.Resources{NanoCPUs: 5e8}, 5e8, 0},
		{"half a core becomes half weight", quotaUnsupported, container.Resources{NanoCPUs: 5e8}, 0, 512},
		{"tiny limit is floored", quotaUnsupported, container.Resources{NanoCPUs: 1}, 0, minCPUShares},
		{"explicit priority weight wins", quotaUnsupported, container.Resources{NanoCPUs: 2e9, CPUShares: 4096}, 0, 4096},
		{"no limit stays untouched", quotaUnsupported, container.Resources{}, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{}
			c.cpuQuota.Store(tt.state)
			r := tt.in
			c.weightCPULimit(context.Background(), "web", &r)
			if r.NanoCPUs != tt.wantNano || r.CPUShares != tt.wantShares {
				t.Errorf("got nano=%d shares=%d, want nano=%d shares=%d", r.NanoCPUs, r.CPUShares, tt.wantNano, tt.wantShares)
			}
		})
	}
}
