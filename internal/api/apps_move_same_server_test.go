package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

// The control plane's node id and "" name one server, so nothing is copied between them.
func TestHandleMoveAppWithVolumes_SameServerSpelledTwoWays_CopiesNothing(t *testing.T) {
	t.Parallel()
	fake := &fakeMoveVolumeRuntime{volumeContent: "tar-bytes"}
	rt, db := newTestRouterWithMoveRuntime(t, fake)
	rt.localNodeID = "node_local"
	cookie := loginTestSession(t, rt, db)
	seedServiceWithVolume(t, db)
	seedNode(t, db, "node_local", "control-plane")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/apps/web/move-with-volumes", `{"node_id":"node_local"}`))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d, body = %s", rec.Code, http.StatusOK, rec.Body.String())
	}
	var got appVolumeMoveResource
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.Status != store.BackupStatusSucceeded || len(got.Steps) != 1 || got.Steps[0].Name != "update_placement" {
		t.Errorf("got = %+v, want a succeeded placement-only move", got)
	}
	if bodies := fake.gotRestoredBodies(); len(bodies) != 0 {
		t.Errorf("volume was written %d times, want 0", len(bodies))
	}
	svc, err := db.GetDesiredService(context.Background(), "web")
	if err != nil {
		t.Fatalf("GetDesiredService() error = %v", err)
	}
	if svc.NodeID != "node_local" {
		t.Errorf("stored NodeID = %q, want node_local", svc.NodeID)
	}
}
