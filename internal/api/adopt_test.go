package api

import (
	"context"
	"errors"
	"log/slog"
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

type adoptPartialDocker struct{ adoptFakeDocker }

func (d adoptPartialDocker) InspectHostContainers(ctx context.Context, secret func(string, string) bool) ([]docker.HostContainer, error) {
	hosts, _ := d.adoptFakeDocker.InspectHostContainers(ctx, secret)
	return hosts, &docker.UndecodableContainersError{IDs: []string{"abc123"}, Err: errors.New("bad port key")}
}

func TestAdoptDiscoverySkipsUnreadableContainers(t *testing.T) {
	rt := &Router{logger: slog.New(slog.DiscardHandler), execRuntime: func(string) (docker.Runtime, error) { return adoptPartialDocker{}, nil }}
	was := readSelf
	t.Cleanup(func() { readSelf = was })
	for name, tt := range map[string]struct {
		self docker.Self
		want int
	}{
		"on the host":                {docker.Self{}, http.StatusOK},
		"another container is ours":  {docker.Self{ID: "fff", InContainer: true}, http.StatusOK},
		"the unreadable one is ours": {docker.Self{ID: "abc", InContainer: true}, http.StatusInternalServerError},
		"own id unknown":             {docker.Self{InContainer: true}, http.StatusInternalServerError},
	} {
		readSelf = func() docker.Self { return tt.self }
		w := httptest.NewRecorder()
		rt.handleAdoptDiscovery(w, httptest.NewRequest(http.MethodGet, "/api/v1/migration/adopt/discovery", nil))
		if w.Code != tt.want {
			t.Errorf("%s: code = %d, want %d: %s", name, w.Code, tt.want, w.Body)
		}
		if tt.want == http.StatusOK && !strings.Contains(w.Body.String(), `"unreadable":1`) {
			t.Errorf("%s: unreadable count missing: %s", name, w.Body)
		}
	}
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
