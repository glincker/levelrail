package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

func TestController_MountBlock(t *testing.T) {
	backend := alwaysHealthy()
	defer backend.Close()
	notMounted := func(string) error {
		return errors.New("path /srv/disk is not a mounted disk, mount it or turn off require_mount")
	}
	mounted := func(string) error { return nil }

	cases := []struct {
		name        string
		require     bool
		check       func(string) error
		wantBlocked bool
	}{
		{"not mounted is refused", true, notMounted, true},
		{"mounted starts", true, mounted, false},
		{"option off ignores the check", false, notMounted, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rt := newFakeRuntime(serverPort(t, backend))
			desired := &store.DesiredService{
				Name: "myapp-web", AppID: "myapp", Image: "img:v1", Port: 80,
				BindMounts: []store.ServiceBindMount{{HostPath: "/srv/disk", ContainerPath: "/data", RequireMount: tc.require}},
			}
			c := New("myapp-web", &fakeStore{svc: desired}, rt, WithMountCheck(tc.check))
			res, err := c.Reconcile(context.Background())
			if err != nil {
				t.Fatalf("Reconcile() error = %v, want nil", err)
			}
			cond := conditionOf(t, res)
			if tc.wantBlocked {
				if cond.Status != reconcile.ConditionFalse || cond.Reason != ReasonBindMountNotMounted || !strings.Contains(cond.Message, "turn off require_mount") {
					t.Errorf("condition = %+v, want NotReady with the mount alert", cond)
				}
				if rt.createCalls != 0 {
					t.Errorf("createCalls = %d, want 0", rt.createCalls)
				}
				return
			}
			if cond.Status != reconcile.ConditionTrue || rt.createCalls == 0 {
				t.Errorf("condition = %+v createCalls = %d, want started", cond, rt.createCalls)
			}
		})
	}
}

func requireMountApp() *store.DesiredService {
	return &store.DesiredService{
		Name: "myapp-web", AppID: "myapp", Image: "img:v1", Port: 80,
		BindMounts: []store.ServiceBindMount{{HostPath: "/srv/disk", ContainerPath: "/data", RequireMount: true}},
	}
}

func TestController_RequireMountDisablesDockerRestart(t *testing.T) {
	backend := alwaysHealthy()
	defer backend.Close()
	rt := &policyRuntime{fakeRuntime: newFakeRuntime(serverPort(t, backend)), policies: map[string]string{}}
	c := New("myapp-web", &fakeStore{svc: requireMountApp()}, rt,
		WithMountCheck(func(string) error { return nil }),
		WithRestartPolicy(func(context.Context) string { return "unless-stopped" }))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := rt.lastCreateSpec.RestartPolicy; got != "no" {
		t.Fatalf("create policy = %q, want no so Docker cannot bind an empty folder after a reboot", got)
	}
}

// After a host boot the container is stopped: the reconciler starts it once
// the disk is mounted, holds it while it is not, and never loops.
func TestController_RequireMountStartsAfterBootOnceMounted(t *testing.T) {
	backend := alwaysHealthy()
	defer backend.Close()
	rt := newFakeRuntime(serverPort(t, backend))
	mounted := true
	c := New("myapp-web", &fakeStore{svc: requireMountApp()}, rt, WithMountCheck(func(string) error {
		if mounted {
			return nil
		}
		return errors.New("path /srv/disk is not a mounted disk, mount it or turn off require_mount")
	}))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	stopAll := func() {
		rt.mu.Lock()
		defer rt.mu.Unlock()
		for _, cs := range rt.containers {
			cs.Running = false
		}
	}
	stopAll()
	mounted = false
	before := rt.startCalls
	res, _ := c.Reconcile(context.Background())
	if cond := conditionOf(t, res); cond.Reason != ReasonBindMountNotMounted || rt.startCalls != before {
		t.Fatalf("unmounted boot: cond %+v starts %d->%d, want held back", cond, before, rt.startCalls)
	}
	mounted = true
	for i := 0; i < 3; i++ {
		if _, err := c.Reconcile(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	if rt.startCalls != before+1 || rt.createCalls != 1 {
		t.Fatalf("starts %d->%d creates %d, want exactly one start and no recreate", before, rt.startCalls, rt.createCalls)
	}
}

func TestController_RequireMountRemoteNodeIsReportedNotChecked(t *testing.T) {
	backend := alwaysHealthy()
	defer backend.Close()
	rt := newFakeRuntime(serverPort(t, backend))
	desired := requireMountApp()
	desired.NodeID = "node-b"
	checked := false
	c := New("myapp-web", &fakeStore{svc: desired}, rt, WithLocalNodeID("node-a"),
		WithMountCheck(func(string) error { checked = true; return errors.New("nope") }))
	res, _ := c.Reconcile(context.Background())
	if checked {
		t.Fatal("remote app was checked against the control plane's mounts")
	}
	found := false
	for _, cond := range res.Conditions {
		if cond.Reason == ReasonBindMountRemoteNodeUnchecked {
			found = true
		}
	}
	if !found {
		t.Fatalf("conditions %+v lack %s", res.Conditions, ReasonBindMountRemoteNodeUnchecked)
	}
}

func TestController_RequireMountLocalNodeIDMatchesWithoutMesh(t *testing.T) {
	backend := alwaysHealthy()
	defer backend.Close()
	rt := newFakeRuntime(serverPort(t, backend))
	desired := requireMountApp()
	desired.NodeID = "node-a"
	c := New("myapp-web", &fakeStore{svc: desired}, rt, WithLocalNodeID("node-a"),
		WithMountCheck(func(string) error { return errors.New("not mounted") }))
	res, _ := c.Reconcile(context.Background())
	if cond := conditionOf(t, res); cond.Reason != ReasonBindMountNotMounted {
		t.Fatalf("cond %+v, want the control plane's own node checked", cond)
	}
}
