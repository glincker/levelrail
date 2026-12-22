package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/network"
	"github.com/glincker/levelrail/internal/nodemove"
)

type fakePeerMesh struct{ delay time.Duration }

func (f fakePeerMesh) MeshStatus(_ context.Context, nodeID string) (network.Status, error) {
	if nodeID == "node_down" {
		return network.Status{}, errors.New("agent not connected")
	}
	time.Sleep(f.delay)
	return network.Status{}, nil
}

func TestMeshConnectivityControlRTT(t *testing.T) {
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db, WithMultiNode(db, nodemove.Config{}, 20000, 20100))
	cookie := loginTestSession(t, rt, db)
	for _, id := range []string{"local", "node_up", "node_down"} {
		seedNode(t, db, id, id)
		if err := db.UpdateNodeMesh(context.Background(), id, "key-"+id, "100.64.0."+id); err != nil {
			t.Fatalf("UpdateNodeMesh: %v", err)
		}
	}
	rt.SetLocalNodeID("local")
	rt.SetMesh(&fakeMeshStatus{}, nil)
	rt.SetMeshPeerStatus(fakePeerMesh{delay: 2 * time.Millisecond})

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/mesh/connectivity", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var got meshConnectivityResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	rtt := map[string]*float64{}
	for _, n := range got.Nodes {
		rtt[n.ID] = n.ControlRTTMS
	}
	if v := rtt["node_up"]; v == nil || *v < 2 {
		t.Errorf("node_up rtt = %v, want at least 2ms", v)
	}
	if rtt["local"] != nil || rtt["node_down"] != nil {
		t.Errorf("local and unreachable servers must omit rtt: %v %v", rtt["local"], rtt["node_down"])
	}
}
