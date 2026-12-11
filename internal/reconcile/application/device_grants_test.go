package application

import (
	"context"
	"errors"
	"io/fs"
	"slices"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/dockerguard"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
	"github.com/glincker/levelrail/internal/store"
)

type fakeDeviceGrants struct {
	grants []store.DeviceGrant
	err    error
}

func (f *fakeDeviceGrants) ListDeviceGrants(context.Context, string) ([]store.DeviceGrant, error) {
	return f.grants, f.err
}

func fakeDevices() dockerguard.DeviceFS {
	char := fstest.MapFS{"c": {Mode: fs.ModeDevice | fs.ModeCharDevice}}
	return dockerguard.DeviceFS{
		EvalSymlinks: func(p string) (string, error) { return p, nil },
		Stat:         func(string) (fs.FileInfo, error) { return char.Stat("c") },
	}
}

func TestDeviceGrants_AttachRevokeAndRefuse(t *testing.T) {
	ctx := context.Background()
	svc := &store.DesiredService{Name: "web", Image: "img:1"}
	rt := newFakeRuntime(0)
	grants := &fakeDeviceGrants{grants: []store.DeviceGrant{{App: "web", Path: "/dev/ttyUSB0"}}}
	c := New("web", &fakeStore{svc: svc}, rt, WithDeviceGrants(grants, "local", fakeDevices()))
	pass := func() {
		t.Helper()
		if _, err := c.Reconcile(ctx); err != nil {
			t.Fatalf("Reconcile: %v", err)
		}
	}

	pass()
	want := []string{"/dev/ttyUSB0:/dev/ttyUSB0"}
	if got := rt.lastCreateSpec; !slices.Equal(got.Devices, want) || !slices.Equal(got.GrantedDevices, want) {
		t.Fatalf("devices = %v granted %v, want %v", got.Devices, got.GrantedDevices, want)
	}
	pass()
	if rt.createCalls != 1 {
		t.Fatalf("creates = %d, want 1: an unchanged grant must not recreate", rt.createCalls)
	}

	grants.err = errors.New("db down")
	if _, err := c.Reconcile(ctx); err == nil || rt.createCalls != 1 {
		t.Fatalf("err = %v creates = %d, want an error and no recreate", err, rt.createCalls)
	}

	grants.err, grants.grants = nil, nil
	pass()
	if rt.createCalls != 2 || len(rt.lastCreateSpec.Devices) != 0 {
		t.Fatalf("creates = %d devices = %v, want a recreate without the device", rt.createCalls, rt.lastCreateSpec.Devices)
	}
}

func TestWithDeviceGrants_BoundToNode(t *testing.T) {
	grants := &fakeDeviceGrants{grants: []store.DeviceGrant{{App: "web", Path: "/dev/video0"}}}
	c := New("web", nil, nil, WithDeviceGrants(grants, "local", fakeDevices()))
	cases := map[string]struct {
		svc  store.DesiredService
		want int
	}{
		"local":         {store.DesiredService{Name: "web"}, 1},
		"local by id":   {store.DesiredService{Name: "web", NodeID: "local"}, 1},
		"moved":         {store.DesiredService{Name: "web", NodeID: "other"}, 0},
		"spread":        {store.DesiredService{Name: "web", ReplicaNodes: []string{"other"}}, 0},
		"forged fields": {store.DesiredService{Name: "web", NodeID: "other", AdminDevices: []string{"/dev/video0"}}, 0},
	}
	for name, tc := range cases {
		got, err := c.withDeviceGrants(context.Background(), &tc.svc)
		if err != nil || len(got.AdminDevices) != tc.want {
			t.Errorf("%s: devices = %v err = %v, want %d", name, got.AdminDevices, err, tc.want)
		}
	}
}

// deviceRuntime reports the devices each container was created with.
type deviceRuntime struct {
	*fakeRuntime
	devices map[string][]string
}

func (d *deviceRuntime) Create(ctx context.Context, spec docker.ContainerSpec) (string, error) {
	id, err := d.fakeRuntime.Create(ctx, spec)
	for _, m := range spec.Devices {
		d.devices[id] = append(d.devices[id], strings.Split(m, ":")[1])
	}
	return id, err
}

func (d *deviceRuntime) InspectDevices(_ context.Context, id string) ([]string, error) {
	return d.devices[id], nil
}

func TestDeviceRevoke_NotBlockedByEarlyReturns(t *testing.T) {
	for name, block := range map[string]func(*store.DesiredService){
		"maintenance hold": func(s *store.DesiredService) { s.MaintenanceHold = "restore" },
		"pending image":    func(s *store.DesiredService) { s.Image = appspec.PendingImageTag },
	} {
		ctx := context.Background()
		svc := &store.DesiredService{Name: "web", Image: "img:1"}
		rt := &deviceRuntime{fakeRuntime: newFakeRuntime(0), devices: map[string][]string{}}
		grants := &fakeDeviceGrants{grants: []store.DeviceGrant{{App: "web", Path: "/dev/ttyUSB0"}}}
		c := New("web", &fakeStore{svc: svc}, rt, WithDeviceGrants(grants, "local", fakeDevices()))
		if _, err := c.Reconcile(ctx); err != nil || len(rt.containers) != 1 {
			t.Fatalf("%s: setup: %v, %d containers", name, err, len(rt.containers))
		}
		block(svc)
		if _, err := c.Reconcile(ctx); err != nil || len(rt.containers) != 1 {
			t.Fatalf("%s: granted container must stay: %v, %d containers", name, err, len(rt.containers))
		}
		grants.grants = nil
		if _, err := c.Reconcile(ctx); err != nil || len(rt.containers) != 0 {
			t.Fatalf("%s: after revoke: %v, %d containers, want 0", name, err, len(rt.containers))
		}
	}
}

func TestDeviceGrants_UnpluggedIsSkippedWithReason(t *testing.T) {
	ctx := context.Background()
	view := fakeDevices()
	plugged := false
	view.EvalSymlinks = func(p string) (string, error) {
		if !plugged {
			return "", fs.ErrNotExist
		}
		return p, nil
	}
	rt := &deviceRuntime{fakeRuntime: newFakeRuntime(0), devices: map[string][]string{}}
	grants := &fakeDeviceGrants{grants: []store.DeviceGrant{{App: "web", Path: "/dev/ttyUSB0"}}}
	c := New("web", &fakeStore{svc: &store.DesiredService{Name: "web", Image: "img:1"}}, rt, WithDeviceGrants(grants, "local", view))

	res, err := c.Reconcile(ctx)
	if err != nil || rt.createCalls != 1 || len(rt.lastCreateSpec.Devices) != 0 {
		t.Fatalf("err = %v creates = %d devices = %v, want a create without the device", err, rt.createCalls, rt.lastCreateSpec.Devices)
	}
	if !slices.ContainsFunc(res.Conditions, func(c reconcile.Condition) bool { return c.Reason == "DeviceUnavailable" }) {
		t.Fatalf("conditions = %v, want DeviceUnavailable", res.Conditions)
	}
	plugged = true
	if _, err := c.Reconcile(ctx); err != nil || len(rt.lastCreateSpec.Devices) != 1 {
		t.Fatalf("err = %v devices = %v, want the device back", err, rt.lastCreateSpec.Devices)
	}
}
