package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
)

type adoptFakeDocker struct{ docker.Runtime }

func (adoptFakeDocker) InspectHostContainers(_ context.Context, secret func(string, string) bool) ([]docker.HostContainer, error) {
	return []docker.HostContainer{{
		ID: "a", Name: "web", Image: "nginx:1", State: "running",
		Env: []docker.HostEnvName{{Name: "API_TOKEN", Secret: secret("API_TOKEN", "x")}},
	}}, nil
}

func TestAdoptDiscoveryHandler(t *testing.T) {
	rt := &Router{execRuntime: func(string) (docker.Runtime, error) { return adoptFakeDocker{}, nil }}
	w := httptest.NewRecorder()
	rt.handleAdoptDiscovery(w, httptest.NewRequest(http.MethodGet, "/api/v1/migration/adopt/discovery", nil))
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `{"name":"API_TOKEN","secret":true}`) {
		t.Fatalf("code=%d body=%s", w.Code, body)
	}

	rt.execRuntime = nil
	w = httptest.NewRecorder()
	rt.handleAdoptDiscovery(w, httptest.NewRequest(http.MethodGet, "/api/v1/migration/adopt/discovery", nil))
	if w.Code != http.StatusNotImplemented {
		t.Fatalf("without docker: %d", w.Code)
	}
}
