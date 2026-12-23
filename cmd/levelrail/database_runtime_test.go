package main

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/store"
)

type fakeRT struct {
	docker.Runtime
	calls []string
}

func (f *fakeRT) Exec(_ context.Context, ref string, _ []string) (io.ReadCloser, error) {
	f.calls = append(f.calls, "exec "+ref)
	return io.NopCloser(strings.NewReader("")), nil
}

func (f *fakeRT) Create(_ context.Context, spec docker.ContainerSpec) (string, error) {
	f.calls = append(f.calls, "create "+spec.Name)
	return "id-" + spec.Name, nil
}

func (f *fakeRT) Start(_ context.Context, id string) error {
	f.calls = append(f.calls, "start "+id)
	return nil
}

type fakeDatabases []store.DesiredDatabase

func (f fakeDatabases) ListDesiredDatabases(context.Context) ([]store.DesiredDatabase, error) {
	return f, nil
}

func TestDBRuntimeRoutesByDatabaseNode(t *testing.T) {
	ctx := context.Background()
	local, remote := &fakeRT{}, &fakeRT{}
	dbs := fakeDatabases{{Name: "orders", NodeID: "n2"}, {Name: "cache"}, {Name: "gone", NodeID: "n3"}}
	offline := errors.New("not registered")
	resolve := func(node string) (docker.Runtime, error) {
		if node == "n3" {
			return nil, offline
		}
		return remote, nil
	}
	r := newDBRuntime(local, dbs, resolve)

	for _, ref := range []string{"db-orders", "db-cache", "web"} {
		if _, err := r.Exec(ctx, ref, nil); err != nil {
			t.Fatal(err)
		}
	}
	id, err := r.Create(ctx, docker.ContainerSpec{Name: "volcopy-1", Volumes: []docker.VolumeMount{{Name: "db-orders-data"}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Start(ctx, id); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(remote.calls, ","); got != "exec db-orders,create volcopy-1,start id-volcopy-1" {
		t.Fatalf("remote calls = %q", got)
	}
	if got := strings.Join(local.calls, ","); got != "exec db-cache,exec web" {
		t.Fatalf("local calls = %q", got)
	}

	dbs[0].NodeID = ""
	if _, err := r.Exec(ctx, "db-orders", nil); err != nil || local.calls[len(local.calls)-1] != "exec db-orders" {
		t.Fatalf("moved database did not follow: %v", err)
	}
	if _, err := r.Exec(ctx, "db-gone", nil); !errors.Is(err, offline) || !strings.Contains(err.Error(), "offline") {
		t.Fatalf("offline error = %v", err)
	}
	only := newLocalOnlyDBRuntime(local, fakeDatabases{{Name: "orders", NodeID: "n2"}}, resolve, "major upgrade")
	if _, err := only.Exec(ctx, "db-orders", nil); !errors.Is(err, errDBRemoteUnsupported) {
		t.Fatalf("local only error = %v", err)
	}
}
