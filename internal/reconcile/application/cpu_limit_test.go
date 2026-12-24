package application

import (
	"context"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestNoteCPUWeightOnRemoteNodeWithoutQuota(t *testing.T) {
	limited := &store.DesiredService{NodeID: "nas", Resources: &store.ServiceResources{NanoCPUs: 5e8}}
	c := &Controller{}
	WithNodeCPULimit(func(id string) docker.CPULimitSupport {
		return map[string]docker.CPULimitSupport{"nas": docker.CPULimitWeight, "old": docker.CPULimitNone}[id]
	})(c)

	got := c.noteCPUWeight(context.Background(), limited, ready("Running"))
	if len(got.Conditions) != 2 || got.Conditions[1].Type != reconcile.ConditionTypeCPULimit {
		t.Fatalf("conditions = %+v, want Ready plus CPULimit", got.Conditions)
	}
	bare := &store.DesiredService{NodeID: "old", Resources: limited.Resources}
	if got := c.noteCPUWeight(context.Background(), bare, ready("Running")); len(got.Conditions) != 2 || got.Conditions[1].Reason != reconcile.ReasonCPUNotEnforced {
		t.Errorf("node without quota or shares got %+v", got.Conditions)
	}
	other := &store.DesiredService{NodeID: "box", Resources: limited.Resources}
	if got := c.noteCPUWeight(context.Background(), other, ready("Running")); len(got.Conditions) != 1 {
		t.Errorf("node with quota got %+v", got.Conditions)
	}
	if got := c.noteCPUWeight(context.Background(), &store.DesiredService{NodeID: "nas"}, ready("Running")); len(got.Conditions) != 1 {
		t.Errorf("app without a CPU limit got %+v", got.Conditions)
	}
}
