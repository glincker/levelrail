package store

import (
	"errors"
	"testing"
	"time"
)

func TestClusterAgentNodeRoleAndBind(t *testing.T) {
	db := openTestDB(t)
	ctx := t.Context()
	now := time.Now().UTC()
	if err := db.SaveNode(ctx, Node{ID: "a1", Name: "agent-1", Status: NodeStatusPending, CreatedAt: now, UpdatedAt: now, Role: NodeRoleClusterAgent, AcceptsAppWorkloads: true}); err != nil {
		t.Fatal(err)
	}
	n, err := db.GetNode(ctx, "a1")
	if err != nil {
		t.Fatal(err)
	}
	if n.Role != NodeRoleClusterAgent || n.Schedulable {
		t.Fatalf("role %q schedulable %v: a cluster agent node must be written unschedulable with its role", n.Role, n.Schedulable)
	}
	if err := db.SaveNode(ctx, Node{ID: "n1", Name: "plain", Status: NodeStatusPending, CreatedAt: now, UpdatedAt: now}); err != nil {
		t.Fatal(err)
	}
	if p, _ := db.GetNode(ctx, "n1"); p.Role != "" || !p.Schedulable {
		t.Fatalf("ordinary node changed: %+v", p)
	}
	roles, err := db.ListNodeRoles(ctx)
	if err != nil || len(roles) != 1 || roles["a1"] != NodeRoleClusterAgent {
		t.Fatalf("roles %v %v", roles, err)
	}
	if err := db.CreateK8sCluster(ctx, K8sCluster{Name: "edge", Server: "agent://edge", Kind: K8sClusterKindAgent}); err != nil {
		t.Fatal(err)
	}
	if err := db.BindK8sClusterAgent(ctx, "edge", "a1"); err != nil {
		t.Fatal(err)
	}
	if err := db.BindK8sClusterAgent(ctx, "edge", "other"); !errors.Is(err, ErrK8sClusterNotFound) {
		t.Fatalf("second bind = %v, want ErrK8sClusterNotFound", err)
	}
	if err := db.UnbindK8sClusterAgent(ctx, "edge", "a1"); err != nil {
		t.Fatal(err)
	}
	if c, _ := db.GetK8sCluster(ctx, "edge"); c.AgentNodeID != "" {
		t.Fatalf("unbind left %q", c.AgentNodeID)
	}
	if err := db.BindK8sClusterAgent(ctx, "edge", "a2"); err != nil {
		t.Fatalf("rebind after unbind: %v", err)
	}
}
