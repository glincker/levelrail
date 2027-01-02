package ups

import (
	"context"
	"fmt"
	"net"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/startorder"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/ups/upsdtest"
)

type fakeSettings map[string]any

func (f fakeSettings) Bool(_ context.Context, k string) bool { v, _ := f[k].(bool); return v }
func (f fakeSettings) Int(_ context.Context, k string) int   { v, _ := f[k].(int); return v }
func (f fakeSettings) Duration(_ context.Context, k string) time.Duration {
	v, _ := f[k].(time.Duration)
	return v
}
func (f fakeSettings) String(_ context.Context, k string) string { v, _ := f[k].(string); return v }
func (f fakeSettings) List(_ context.Context, k string) []string { v, _ := f[k].([]string); return v }

// fakeWorld is both the stop store and the workloads: "web" starts after
// database "db"; "idle" was stopped by the user.
type fakeWorld struct {
	suspended  map[startorder.Ref]bool
	rows       map[startorder.Ref]store.UPSStopped
	calls      []string
	upgrading  startorder.Ref
	volumeWork startorder.Ref
	restoring  startorder.Ref
}

var (
	web  = startorder.App("web")
	idle = startorder.App("idle")
	db   = startorder.Database("db")
)

func (f *fakeWorld) StartGraph(context.Context) (startorder.Graph, []store.DesiredService, error) {
	return startorder.Graph{web: {db}}, []store.DesiredService{
		{Name: "web", Suspended: f.suspended[web]},
		{Name: "idle", Suspended: f.suspended[idle]},
	}, nil
}

func (f *fakeWorld) ListDesiredDatabases(context.Context) ([]store.DesiredDatabase, error) {
	return []store.DesiredDatabase{{Name: "db", Suspended: f.suspended[db]}}, nil
}

func (f *fakeWorld) ListUPSStopped(context.Context) ([]store.UPSStopped, error) {
	var out []store.UPSStopped
	for _, r := range f.rows {
		out = append(out, r)
	}
	slices.SortFunc(out, func(a, b store.UPSStopped) int { return b.Stage - a.Stage })
	return out, nil
}

func (f *fakeWorld) PutUPSStopped(_ context.Context, s store.UPSStopped) error {
	f.rows[s.Ref] = s
	return nil
}

func (f *fakeWorld) DeleteUPSStopped(_ context.Context, ref startorder.Ref) error {
	delete(f.rows, ref)
	return nil
}

func (f *fakeWorld) SetSuspended(_ context.Context, ref startorder.Ref, on bool) error {
	if !on && ref == f.upgrading {
		return store.ErrDatabaseUpgradeActive
	}
	if !on && ref == f.restoring {
		return &store.DatabaseRestoreHeldError{SafetyVolume: "copy"}
	}
	if !on && ref == f.volumeWork {
		return fmt.Errorf("%w: a restore waits", store.ErrStartHeldByVolumeWork)
	}
	f.suspended[ref] = on
	verb := "start "
	if on {
		verb = "stop "
	}
	f.calls = append(f.calls, verb+ref.String())
	return nil
}

func (f *fakeWorld) Running(_ context.Context, ref startorder.Ref) (bool, error) {
	return !f.suspended[ref], nil
}

func (f *fakeWorld) Ready(ctx context.Context, ref startorder.Ref) (bool, error) {
	return f.Running(ctx, ref)
}

func TestMonitorOrderedStopAndRestore(t *testing.T) {
	srv := upsdtest.New(t)
	world := &fakeWorld{suspended: map[startorder.Ref]bool{idle: true}, rows: map[startorder.Ref]store.UPSStopped{}}
	settings := fakeSettings{
		runtimesettings.KeyUPSEnabled:         true,
		runtimesettings.KeyUPSHost:            "127.0.0.1",
		runtimesettings.KeyUPSName:            "ups",
		runtimesettings.KeyUPSShutdownEnabled: true,
		runtimesettings.KeyUPSShutdownCharge:  30,
		runtimesettings.KeyUPSConfirmReadings: 2,
		runtimesettings.KeyUPSRestoreDelay:    time.Minute,
		runtimesettings.KeyUPSStageWait:       time.Minute,
	}
	settings[runtimesettings.KeyUPSPort] = port(t, srv.Addr())
	now := time.Unix(0, 0)
	clock := func() time.Time { return now }
	m := &Monitor{Settings: settings, Now: clock, Stopper: &Stopper{Store: world, Workloads: world, Now: clock}}
	tick := func(n int) {
		for range n {
			now = now.Add(2 * time.Minute)
			m.Tick(context.Background())
		}
	}

	srv.Set("OB", 20)
	tick(1)
	if len(world.calls) != 0 {
		t.Fatalf("one low reading must not stop anything: %v", world.calls)
	}
	srv.Fail("DATA-STALE")
	tick(3)
	if len(world.calls) != 0 || m.Status().Phase != PhaseUnknown {
		t.Fatalf("stale data must not stop anything: %v %s", world.calls, m.Status().Phase)
	}
	srv.Set("OB", 20)
	tick(5)
	if want := []string{"stop app:web", "stop database:db"}; !slices.Equal(world.calls, want) {
		t.Fatalf("stop order = %v, want %v", world.calls, want)
	}

	world.calls = nil
	srv.Close()
	tick(3)
	if len(world.calls) != 0 {
		t.Fatalf("a lost connection must not start or stop anything: %v", world.calls)
	}

	back := upsdtest.New(t)
	back.Set("OL", 40)
	settings[runtimesettings.KeyUPSPort] = port(t, back.Addr())
	tick(6)
	if want := []string{"start database:db", "start app:web"}; !slices.Equal(world.calls, want) {
		t.Fatalf("start order = %v, want %v", world.calls, want)
	}
	if !world.suspended[idle] {
		t.Fatal("an app the user stopped must stay stopped")
	}
}

func port(t *testing.T, addr string) int {
	t.Helper()
	_, p, err := net.SplitHostPort(addr)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(p)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestRestoreLeavesHeldWorkloadsAndContinues(t *testing.T) {
	for name, world := range map[string]*fakeWorld{
		"major upgrade":   {upgrading: db},
		"volume work":     {volumeWork: db},
		"cut off restore": {restoring: db},
	} {
		t.Run(name, func(t *testing.T) {
			world.suspended = map[startorder.Ref]bool{db: true, web: true}
			world.rows = map[startorder.Ref]store.UPSStopped{
				db: {Ref: db, Stage: 1, State: store.UPSStoppedByUs}, web: {Ref: web, State: store.UPSStoppedByUs},
			}
			if err := (&Stopper{Store: world, Workloads: world}).RestoreNow(context.Background()); err != nil {
				t.Fatal(err)
			}
			if !world.suspended[db] || world.suspended[web] || len(world.rows) != 0 {
				t.Errorf("suspended %v rows %v, want the held one left alone and web started", world.suspended, world.rows)
			}
		})
	}
}
