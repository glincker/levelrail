package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/agent"
	"github.com/glincker/levelrail/internal/backup"
	"github.com/glincker/levelrail/internal/docker"
)

// The restore's unused-name check must get an answer from the local node by either of its ids,
// and must see a volume that carries no label of this instance.
func TestLocalNodeConfirmsVolumeNames(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case strings.HasSuffix(r.URL.Path, "/_ping"):
			w.Header().Set("Api-Version", "1.47")
		case strings.HasSuffix(r.URL.Path, "/volumes/app-web-taken"):
			_, _ = w.Write([]byte(`{"Name":"app-web-taken"}`))
		case strings.HasSuffix(r.URL.Path, "/volumes/app-web-broken"):
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"message":"boom"}`))
		case strings.HasSuffix(r.URL.Path, "/system/df"):
			_, _ = w.Write([]byte(`{"Volumes":[{"Name":"app-web-taken"}]}`))
		case strings.HasSuffix(r.URL.Path, "/containers/json"):
			_, _ = w.Write([]byte(`[]`))
		default:
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"no such volume"}`))
		}
	}))
	defer srv.Close()
	t.Setenv("APP_CONTAINER_RUNTIME_SOCKET", "")
	t.Setenv("DOCKER_HOST", "tcp://"+strings.TrimPrefix(srv.URL, "http://"))
	client, err := docker.NewClient(docker.WithInstanceLabel("test.instance", "inst_1"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	registry := agent.NewRegistry()
	registry.SetLocal("node_local", agent.NewLocal(client))

	p := &backup.Protection{}
	for _, nodeID := range []string{"", "node_local"} {
		rt, err := execNodeTransport(client, registry, nodeID)
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]bool{"app-web-fresh": false, "app-web-taken": true} {
			exists, known, err := p.VolumeExists(context.Background(), rt, name)
			if err != nil || !known || exists != want {
				t.Errorf("node %q volume %q: exists = %v, known = %v, err = %v, want exists = %v", nodeID, name, exists, known, err, want)
			}
		}
		if _, known, err := p.VolumeExists(context.Background(), rt, "app-web-broken"); err == nil || known {
			t.Errorf("node %q: a failed check was reported as an answer", nodeID)
		}
	}
	// A runtime that cannot check stays unknown, so an explicit name is still refused.
	if _, known, err := p.VolumeExists(context.Background(), agent.NewLocal(struct{ docker.Runtime }{}), "x"); known || err != nil {
		t.Errorf("unsupported runtime: known = %v, err = %v", known, err)
	}
}
