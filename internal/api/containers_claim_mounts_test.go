package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type claimMountDocker struct{ docker.Runtime }

func (claimMountDocker) InspectHostContainers(context.Context, func(string, string) bool) ([]docker.HostContainer, error) {
	return []docker.HostContainer{{ID: "orphan-id", Name: "media", Mounts: []docker.HostMount{{Type: "bind", Source: "/srv/media", Target: "/config"}}}}, nil
}

func TestHandleClaimOrphanedContainer_LostMounts(t *testing.T) {
	lister := &fakeContainerLister{containers: []docker.ContainerState{{ID: "orphan-id", Name: "media", Image: "nginx:1.27"}}}
	rt, db := newTestRouterWithOrphanedContainers(t, lister, &fakeOrphanedContainerManager{})
	rt.execRuntime = func(string) (docker.Runtime, error) { return claimMountDocker{}, nil }
	cookie := loginTestSession(t, rt, db)
	claim := func(body string) int {
		rec := httptest.NewRecorder()
		rt.Handler().ServeHTTP(rec, authedRequest(t, cookie, http.MethodPost, "/api/v1/system/containers/media/claim", body))
		return rec.Code
	}

	if got := claim(""); got != http.StatusConflict {
		t.Fatalf("claim without accept_losses = %d, want 409", got)
	}
	if got := claim(`{"accept_losses":true}`); got != http.StatusCreated {
		t.Fatalf("claim with accept_losses = %d, want 201", got)
	}
	svc, err := db.GetDesiredService(context.Background(), "media")
	if err != nil || !svc.Suspended {
		t.Fatalf("copy that lost mounts must be stopped: %+v, %v", svc, err)
	}
}
