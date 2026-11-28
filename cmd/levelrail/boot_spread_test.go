package main

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// inertRuntime embeds a nil Runtime: controllers are only built here, never reconciled.
type inertRuntime struct{ docker.Runtime }

func spreadBootDeps(t *testing.T) dynamicSourceDeps {
	t.Helper()
	db, err := store.Open(context.Background(), filepath.Join(t.TempDir(), "levelrail.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return dynamicSourceDeps{db: db, runtime: inertRuntime{}, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
}

func TestSpreadBootSettingOffBuildsPlainController(t *testing.T) {
	deps := spreadBootDeps(t)
	svcs := []store.DesiredService{{Name: "web", Image: "img:1", Port: 80, Replicas: 3}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.Controller); !ok {
		t.Fatalf("controller = %T, want the plain application controller with the setting off", ctls[0])
	}
}

func TestSpreadBootLeftoverSpreadGetsWrapper(t *testing.T) {
	deps := spreadBootDeps(t)
	svcs := []store.DesiredService{{Name: "web", Image: "img:1", Port: 80, Replicas: 2, ReplicaNodes: []string{"", ""}}}
	ctls := appControllersFor(context.Background(), deps, svcs)
	if _, ok := ctls[0].(*application.SpreadController); !ok {
		t.Fatalf("controller = %T, want the spread controller to unwind a leftover spread", ctls[0])
	}
	if ctls[0].Name() != application.ControllerName("web") {
		t.Fatalf("name = %q, want the plain application identity", ctls[0].Name())
	}
}

func TestSpreadBootActiveNodesResetEachPass(t *testing.T) {
	deps := spreadBootDeps(t)
	svc := store.DesiredService{Name: "web", Image: "img:1", Port: 80, Replicas: 2}
	plan := func(context.Context, *store.DesiredService) ([]string, string) { return nil, "" }
	sd := spreadDepsFor(context.Background(), deps, svc, nil, nil, plan)
	if sd.Begin == nil {
		t.Fatal("spreadControllerFor must wire Begin so each pass resets the active nodes")
	}
	sd.Begin([]string{"", "n2"})
	if _, ok := sd.Build("", []int{}, nil).(noopSub); !ok {
		t.Fatal("a cleanup of the home node must be skipped while it serves a live replica")
	}
	sd.Begin([]string{"n2"})
	if _, ok := sd.Build("", []int{}, nil).(noopSub); ok {
		t.Error("the home node stayed active after the plan dropped it, its cleanup would never run")
	}
	sd.Begin(nil)
	if _, ok := sd.Build("", []int{}, nil).(noopSub); ok {
		t.Error("teardown reset must leave no node active")
	}
}

func TestSpreadBootSettledNodeLeavesCleanupSet(t *testing.T) {
	sharedSpreadCleanup.add("svc-x", "n1")
	if _, err := (noopSub{svc: "svc-x", node: "n1"}).Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := sharedSpreadCleanup.list("svc-x"); len(got) != 0 {
		t.Errorf("cleanup set = %v, want empty once the node is known to be serving", got)
	}
}
