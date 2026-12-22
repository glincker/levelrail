package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

func TestNodeLocalAlias(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	seedNode(t, db, "local_abc", "host1")
	rt.SetLocalNodeID("local_abc")

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/local/events", ""))
	if rec.Code != http.StatusOK {
		t.Fatalf("path alias status = %d, body = %s", rec.Code, rec.Body.String())
	}
	for _, id := range []string{"local", "local_abc"} {
		// The seeded node has no heartbeat, so only the lookup is asserted.
		err := rt.checkPlacement(context.Background(), "app", "missing", rt.canonicalNodeID(id))
		if err != nil && strings.Contains(err.Error(), "not registered") {
			t.Errorf("checkPlacement(%q) = %v", id, err)
		}
	}

	rec = httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/deploy-targets", ""))
	var got []deployTargetGroup
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(got) != 1 || len(got[0].Nodes) != 1 || got[0].Nodes[0].ID != "" || !got[0].Nodes[0].IsLocal {
		t.Errorf("control plane must be listed once: %+v", got)
	}
}

func TestBuiltInHostListsItsResourcesWithoutANodeRow(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	if err := db.SaveDesiredService(context.Background(), store.DesiredService{Name: "web", Image: "nginx:1"}); err != nil {
		t.Fatalf("save service: %v", err)
	}

	rec := httptest.NewRecorder()
	rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodGet, "/api/v1/nodes/local/resources", ""))
	var got nodeResourcesResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s, err = %v", rec.Code, rec.Body.String(), err)
	}
	if len(got.Resources) != 1 || got.Resources[0].Name != "web" {
		t.Errorf("resources = %+v", got.Resources)
	}
}
