package api

import (
	"context"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/nodemove"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// moveNodeRuntime is a node with one database container and a set of volumes.
type moveNodeRuntime struct {
	docker.Runtime
	container *docker.ContainerState
	volumes   []string
}

func (n *moveNodeRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return n.container, nil
}

func (n *moveNodeRuntime) ListNodeVolumes(context.Context) ([]docker.NamedVolume, error) {
	out := make([]docker.NamedVolume, 0, len(n.volumes))
	for _, v := range n.volumes {
		out = append(out, docker.NamedVolume{Name: v})
	}
	return out, nil
}

func (n *moveNodeRuntime) RemoveVolume(_ context.Context, name string) error {
	n.volumes = slices.DeleteFunc(n.volumes, func(v string) bool { return v == name })
	return nil
}

func newMoveTargetExecutor(t *testing.T, nodes map[string]*moveNodeRuntime) (*moveExecutor, *store.DB) {
	t.Helper()
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithExecRuntime(func(id string) (docker.Runtime, error) { return nodes[id], nil }),
		WithMultiNode(db, nodemove.Config{}, 21000, 21999))
	return rt.moveExec(), db
}

func TestRemoveCreatedVolumesKeepsTheOnlyCopy(t *testing.T) {
	src := &moveNodeRuntime{volumes: []string{"db-main-data"}}
	dst := &moveNodeRuntime{volumes: []string{"db-main-data", "db-main-wal-archive"}}
	e, _ := newMoveTargetExecutor(t, map[string]*moveNodeRuntime{"a": src, "b": dst})
	m := store.NodeMove{ID: "mv_1", Kind: store.NodeMoveKindDatabase, Resource: "main", FromNodeID: "a", ToNodeID: "b"}
	err := e.RemoveCreatedVolumes(context.Background(), m, databaseVolumeNames("main"))
	if !nodemove.IsPermanent(err) {
		t.Fatalf("err = %v, want the kept volume reported", err)
	}
	if !slices.Equal(dst.volumes, []string{"db-main-wal-archive"}) || len(src.volumes) != 1 {
		t.Fatalf("target %v, source %v", dst.volumes, src.volumes)
	}
}

func TestReadyIgnoresALeftoverDatabaseContainer(t *testing.T) {
	ctx := context.Background()
	dst := &moveNodeRuntime{container: &docker.ContainerState{ID: "old", Name: "db-main", Running: true}}
	e, db := newMoveTargetExecutor(t, map[string]*moveNodeRuntime{"b": dst})
	since := time.Now().Add(-time.Minute)
	if err := db.UpsertConditions(ctx, databaseControllerName("main"), []reconcile.Condition{{Type: reconcile.ConditionTypeReady, Status: reconcile.ConditionTrue}}); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		stale []string
		want  bool
	}{{[]string{"old"}, false}, {nil, true}} {
		ready, reason, err := e.Ready(ctx, store.NodeMoveKindDatabase, "main", "b", since, tt.stale)
		if err != nil || ready != tt.want {
			t.Fatalf("stale %v: ready = %v (%s), err %v", tt.stale, ready, reason, err)
		}
	}
}

// setAsideRuntime holds earlier data and is canceled while it is copied aside.
type setAsideRuntime struct {
	fakeMoveVolumeRuntime
	moveNodeRuntime
	cancel context.CancelFunc
}

func (n *setAsideRuntime) InspectByName(context.Context, string) (*docker.ContainerState, error) {
	return nil, nil
}

func (n *setAsideRuntime) EnsureVolume(_ context.Context, name string) error {
	if !slices.Contains(n.volumes, name) {
		n.volumes = append(n.volumes, name)
	}
	return nil
}

func (n *setAsideRuntime) RemoveVolume(ctx context.Context, name string) error {
	return errors.Join(ctx.Err(), n.moveNodeRuntime.RemoveVolume(ctx, name))
}

func (n *setAsideRuntime) Exec(ctx context.Context, _ string, cmd []string) (io.ReadCloser, error) {
	if strings.Contains(strings.Join(cmd, " "), "cp -a") {
		n.cancel()
		return nil, ctx.Err()
	}
	return io.NopCloser(strings.NewReader("files")), nil
}

func TestSetAsideCanceledLeavesNoPartialCopy(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	dst := &setAsideRuntime{cancel: cancel}
	dst.volumes = []string{"db-main-data"}
	db := openTestDB(t)
	rt := NewRouter(discardLogger(), testBrand(), db,
		WithExecRuntime(func(string) (docker.Runtime, error) { return dst, nil }),
		WithMultiNode(db, nodemove.Config{}, 21000, 21999))
	m := store.NodeMove{ID: "mv_1", Kind: store.NodeMoveKindDatabase, Resource: "main", FromNodeID: "a", ToNodeID: "b"}
	name, err := rt.moveExec().SetAside(ctx, m)
	if name != "" || !errors.Is(err, context.Canceled) {
		t.Fatalf("SetAside = %q, %v, want canceled", name, err)
	}
	if !slices.Equal(dst.volumes, []string{"db-main-data"}) {
		t.Fatalf("target volumes = %v, want only the earlier data", dst.volumes)
	}
}
