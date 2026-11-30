package api

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
)

type fakeRelay struct {
	connected map[string]bool
	opened    []string
}

func (f *fakeRelay) OpenK8sTunnel(_ context.Context, id string) (*agent.TunnelConn, error) {
	f.opened = append(f.opened, id)
	return nil, agent.ErrTunnelUnsupported
}
func (f *fakeRelay) NodeConnected(id string) bool     { return f.connected[id] }
func (f *fakeRelay) NodeCapabilities(string) []string { return nil }

func TestK8sRelayDialOnlyStoredNode(t *testing.T) {
	f := &fakeRelay{connected: map[string]bool{"node-a": true, "node-b": true}}
	if _, err := k8sRelayDial(f, "")(t.Context()); !errors.Is(err, errK8sAgentPending) {
		t.Fatalf("pending: %v", err)
	}
	if _, err := k8sRelayDial(f, "node-c")(t.Context()); !errors.Is(err, errK8sAgentOffline) {
		t.Fatalf("offline: %v", err)
	}
	_, _ = k8sRelayDial(f, "node-a")(t.Context())
	if len(f.opened) != 1 || f.opened[0] != "node-a" {
		t.Fatalf("opened %v, want only node-a", f.opened)
	}
}

func TestK8sRelayClass(t *testing.T) {
	cases := map[string]error{"ok": nil, "pending": errK8sAgentPending, "agent_offline": errK8sAgentOffline, "agent_unsupported": agent.ErrAgentLacksCapability}
	for want, err := range cases {
		if got := k8sRelayClass(err); got != want {
			t.Errorf("%v: got %s want %s", err, got, want)
		}
	}
}

func (e *k8sEnv) agentRouter(t *testing.T, image string) *Router {
	t.Helper()
	rt := NewRouter(discardLogger(), testBrand(), e.db)
	rt.runtimeSettings = runtimesettings.New(e.db, func(k string) (string, bool) {
		switch k {
		case "APP_K8S_CLUSTERS_ENABLED", "APP_K8S_CLUSTER_AGENT_ENABLED":
			return "true", true
		case "APP_K8S_CLUSTER_AGENT_IMAGE":
			return image, image != ""
		}
		return "", false
	})
	return rt
}

func TestK8sAgentConnectRefusedWithoutImage(t *testing.T) {
	e := newK8sEnv(t, false, false)
	rt := e.agentRouter(t, "")
	rec := e.do(rt, "POST", k8sClustersPath, `{"name":"edge","kind":"agent","control_plane_addr":"cp.example.com:9443"}`)
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), errCodeK8sAgentImageUnset) {
		t.Fatalf("connect = %d %s, want 409 %s", rec.Code, rec.Body.String(), errCodeK8sAgentImageUnset)
	}
	if _, err := e.db.GetK8sCluster(t.Context(), "edge"); err == nil {
		t.Fatal("refused connect left a cluster row")
	}
}

func TestK8sAgentConnectHealthAndDisconnectRevokes(t *testing.T) {
	e := newK8sEnv(t, false, false)
	rt := e.agentRouter(t, "registry.example/agent@sha256:"+strings.Repeat("a", 64))
	rec := e.do(rt, "POST", k8sClustersPath, `{"name":"edge","kind":"agent","control_plane_addr":"cp.example.com:9443","namespaces":["apps"]}`)
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), "manifest") {
		t.Fatalf("connect = %d %s", rec.Code, rec.Body.String())
	}
	// Pending: no node yet, health still answers and says so.
	h := e.do(rt, "GET", k8sClustersPath+"/edge/health", "")
	if h.Code != http.StatusOK || !strings.Contains(h.Body.String(), `"agent_connected":false`) || !strings.Contains(h.Body.String(), `"relay_class":"pending"`) {
		t.Fatalf("pending health = %d %s", h.Code, h.Body.String())
	}
	ctx := t.Context()
	now := time.Now()
	if err := e.db.SaveNode(ctx, store.Node{ID: "agentnode", Name: "edge-agent", Status: store.NodeStatusOnline, CreatedAt: now, UpdatedAt: now, Role: store.NodeRoleClusterAgent}); err != nil {
		t.Fatal(err)
	}
	if err := e.db.BindK8sClusterAgent(ctx, "edge", "agentnode"); err != nil {
		t.Fatal(err)
	}
	// Bound but no live session: offline, never a hang.
	h = e.do(rt, "GET", k8sClustersPath+"/edge/health", "")
	if !strings.Contains(h.Body.String(), `"agent_connected":false`) || !strings.Contains(h.Body.String(), `"relay_class":"agent_offline"`) {
		t.Fatalf("offline health = %d %s", h.Code, h.Body.String())
	}
	if d := e.do(rt, "DELETE", k8sClustersPath+"/edge", ""); d.Code != http.StatusNoContent {
		t.Fatalf("disconnect = %d %s", d.Code, d.Body.String())
	}
	n, err := e.db.GetNode(ctx, "agentnode")
	if err != nil || n.CertRevokedAt == nil {
		t.Fatalf("disconnect left the agent cert valid: %+v %v", n, err)
	}
}

func TestClusterAgentNodeRefusedAsPlacementTarget(t *testing.T) {
	e := newK8sEnv(t, false, false)
	rt := e.agentRouter(t, "")
	now := time.Now()
	if err := e.db.SaveNode(t.Context(), store.Node{ID: "agentnode", Name: "edge-agent", Status: store.NodeStatusOnline, CreatedAt: now, UpdatedAt: now, Role: store.NodeRoleClusterAgent, AcceptsAppWorkloads: true}); err != nil {
		t.Fatal(err)
	}
	if err := rt.validatePlacementTarget(t.Context(), "agentnode"); !errors.Is(err, errNodeClusterAgent) {
		t.Fatalf("pinning an app on a cluster agent node = %v, want errNodeClusterAgent", err)
	}
	if rec := e.do(rt, "PUT", "/api/v1/nodes/agentnode/workloads", `{"accepts_app_workloads":true,"accepts_build_workloads":true}`); rec.Code != http.StatusConflict {
		t.Fatalf("workloads on agent node = %d, want 409", rec.Code)
	}
	if rec := e.do(rt, "POST", "/api/v1/nodes/agentnode/uncordon", ""); rec.Code != http.StatusConflict {
		t.Fatalf("uncordon agent node = %d, want 409", rec.Code)
	}
}
