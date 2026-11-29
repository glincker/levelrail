package api

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

type fakeCapSessions struct{ caps map[string][]string }

func (f fakeCapSessions) Disconnect(string)                   {}
func (f fakeCapSessions) NodeCapabilities(id string) []string { return f.caps[id] }

func setFenceRequired(t *testing.T, rt *Router, on string) {
	t.Helper()
	if _, err := rt.runtimeSettings.Set(context.Background(), runtimesettings.KeyAgentFenceRequired, json.RawMessage(on), "test"); err != nil {
		t.Fatal(err)
	}
}

func TestSpreadPlanSkipsNodeWithoutFenceCap(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t, WithNodeSessionCloser(fakeCapSessions{caps: map[string][]string{
		"n1": {agent.CapFenceToken}, "n2": {agent.CapFenceToken}, "n3": {"host_probe"},
	}}))
	ctx := context.Background()
	for _, id := range []string{"n1", "n2", "n3"} {
		seedMNNode(t, db, id, nil)
	}
	enableSpread(t, rt, "true")
	setFenceRequired(t, rt, "true")
	svc := spreadSvc("web", 3)
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	got, why := planned(ctx, rt, svc)
	c := countNodes(got.ReplicaNodes)
	if why != "" || len(got.ReplicaNodes) != 3 || c["n3"] != 0 || c["n1"] == 0 || c["n2"] == 0 {
		t.Fatalf("n3 must be skipped, got %v %q", got.ReplicaNodes, why)
	}
}

func TestSpreadPlanKeepsNodeWithoutFenceCapWhenSettingOff(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t, WithNodeSessionCloser(fakeCapSessions{}))
	ctx := context.Background()
	for _, id := range []string{"n1", "n2", "n3"} {
		seedMNNode(t, db, id, nil)
	}
	enableSpread(t, rt, "true")
	svc := spreadSvc("web", 3)
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	got, why := planned(ctx, rt, svc)
	if why != "" || len(countNodes(got.ReplicaNodes)) != 3 {
		t.Fatalf("setting off must keep every node, got %v %q", got.ReplicaNodes, why)
	}
}

func TestSpreadPlanAllNodesLackFenceCapStaysHome(t *testing.T) {
	rt, db, _ := newMultiNodeRouter(t, WithNodeSessionCloser(fakeCapSessions{}))
	ctx := context.Background()
	for _, id := range []string{"n1", "n2"} {
		seedMNNode(t, db, id, nil)
	}
	enableSpread(t, rt, "true")
	setFenceRequired(t, rt, "true")
	svc := spreadSvc("web", 2)
	if err := db.SaveDesiredService(ctx, svc); err != nil {
		t.Fatal(err)
	}
	got, why := planned(ctx, rt, svc)
	if got.ReplicaNodes != nil || !strings.Contains(why, "fence") || !strings.Contains(why, "n1") {
		t.Fatalf("want home node only with a reason naming the nodes, got %v %q", got.ReplicaNodes, why)
	}
}
