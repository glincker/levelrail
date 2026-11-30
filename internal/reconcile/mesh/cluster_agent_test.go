package mesh

import (
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestInventorySkipsClusterAgentNodes(t *testing.T) {
	c := &Controller{}
	inv, invalid := c.toInventory([]store.Node{
		{ID: "a", Name: "plain"},
		{ID: "b", Name: "agent", Role: store.NodeRoleClusterAgent},
	})
	if len(invalid) != 0 || len(inv) != 1 || inv[0].ID != "a" {
		t.Fatalf("inventory %+v invalid %+v: a cluster agent node must stay out of the mesh", inv, invalid)
	}
}
