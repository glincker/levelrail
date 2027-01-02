package api

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/glincker/levelrail/internal/store"
)

type nodeAppsReadFails struct{ AppStore }

func (nodeAppsReadFails) ListDesiredServicesByNode(context.Context, string) ([]store.DesiredService, error) {
	return nil, errors.New("read failed")
}

func TestDrainRefusedWhenAppsCannotBeListed(t *testing.T) {
	rt, db := newTestRouter(t)
	cookie := loginTestSession(t, rt, db)
	rt.apps = nodeAppsReadFails{rt.apps}
	// 500 before the node lookup (which would 404) shows no drain was started.
	rec := serve(rt, authedRequest(t, cookie, http.MethodPost, "/api/v1/nodes/node_a/drain", ""))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("drain = %d %s, want 500", rec.Code, rec.Body.String())
	}
}
