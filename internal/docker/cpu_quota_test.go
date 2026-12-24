package docker

import (
	"context"
	"strings"
	"testing"

	"github.com/docker/docker/api/types/container"
)

func TestWeightCPULimit(t *testing.T) {
	tests := []struct {
		name       string
		state      CPULimitSupport
		in         container.Resources
		wantNano   int64
		wantShares int64
	}{
		{"quota supported keeps the cap", CPULimitHard, container.Resources{NanoCPUs: 5e8}, 5e8, 0},
		{"unknown host keeps the cap", CPULimitUnknown, container.Resources{NanoCPUs: 5e8}, 5e8, 0},
		{"half a core becomes half weight", CPULimitWeight, container.Resources{NanoCPUs: 5e8}, 0, 512},
		{"tiny limit is floored", CPULimitWeight, container.Resources{NanoCPUs: 1}, 0, minCPUShares},
		{"explicit priority weight wins", CPULimitWeight, container.Resources{NanoCPUs: 2e9, CPUShares: 4096}, 0, 4096},
		{"no quota and no shares drops the limit", CPULimitNone, container.Resources{NanoCPUs: 5e8}, 0, 0},
		{"no limit stays untouched", CPULimitWeight, container.Resources{}, 0, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := &Client{}
			c.cpuLimit.Store(int32(tt.state))
			r := tt.in
			c.weightCPULimit(context.Background(), "web", &r)
			if r.NanoCPUs != tt.wantNano || r.CPUShares != tt.wantShares {
				t.Errorf("got nano=%d shares=%d, want nano=%d shares=%d", r.NanoCPUs, r.CPUShares, tt.wantNano, tt.wantShares)
			}
		})
	}
}

func TestCPULimitSupportOf(t *testing.T) {
	tests := []struct {
		quota, shares bool
		want          CPULimitSupport
	}{{true, true, CPULimitHard}, {true, false, CPULimitHard}, {false, true, CPULimitWeight}, {false, false, CPULimitNone}}
	for _, tt := range tests {
		if got := CPULimitSupportOf(tt.quota, tt.shares); got != tt.want {
			t.Errorf("CPULimitSupportOf(%v, %v) = %v, want %v", tt.quota, tt.shares, got, tt.want)
		}
	}
	if !strings.Contains(CPULimitNone.Message(), "not enforced") || CPULimitHard.Message() != "" {
		t.Error("only a limit that is not a hard cap may carry a message")
	}
}
