package ingress

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

// startedRuntime reports each container's process start, which a restart in
// place moves while Created stays put.
type startedRuntime struct {
	*fakeRuntime
	started map[string]time.Time
}

func (r *startedRuntime) InspectExitState(ctx context.Context, name string) (*docker.ExitState, error) {
	cs, err := r.InspectByName(ctx, name)
	if err != nil || cs == nil {
		return nil, err
	}
	return &docker.ExitState{Running: cs.Running, StartedAt: r.started[name]}, nil
}

func attemptAt(image string, at time.Time) store.DeployAttempt {
	return store.DeployAttempt{Image: image, Status: store.DeployAttemptStatusSucceeded, StartedAt: at}
}

// rollbackRig is v2 serving, v1 held, and a rollback to v1 that started at
// rollbackAt. The v1 process started at v1Started.
func rollbackRig(t *testing.T, v1Started time.Time, notReady bool, readyAt time.Time) (*Controller, *fakeApplier) {
	t.Helper()
	now := time.Now()
	base := now.Add(-time.Hour)
	rollbackAt := now.Add(-5 * time.Second)
	desired := store.DesiredService{Name: "web", Image: "img:v1", Port: 80, Domains: []string{"web.example.com"}}
	fake := newFakeRuntime()
	seedRelease(fake, "web", "img:v1", 34561, base)
	seedRelease(fake, "web", "img:v2", 34562, base.Add(3*time.Minute))
	rt := &startedRuntime{fakeRuntime: fake, started: map[string]time.Time{
		application.ContainerName("web", "img:v1", ""): v1Started,
		application.ContainerName("web", "img:v2", ""): base.Add(3 * time.Minute),
	}}
	st := &fakeStore{
		services: []store.DesiredService{desired},
		attempts: map[string][]store.DeployAttempt{"web": {
			attemptAt("img:v1", rollbackAt), attemptAt("img:v2", base.Add(3*time.Minute)), attemptAt("img:v1", base),
		}},
		readyAt: map[string]time.Time{"web": readyAt},
	}
	if notReady {
		st.notReadyServices = map[string]bool{"web": true}
	}
	applier := &fakeApplier{}
	return New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler))), applier
}

// R1-1: a digest-pinned rollback restarts the held v1 container in place.
// Until the restarted process passes readiness, traffic stays on v2.
func TestRollback_RestartInPlace_WaitsForReadiness(t *testing.T) {
	now := time.Now()
	tests := []struct {
		name     string
		started  time.Time
		notReady bool
		readyAt  time.Time
		want     string
	}{
		{"pending readiness after restart", now, true, time.Time{}, "127.0.0.1:34562"},
		{"stale Ready from before the rollback", now, false, now.Add(-10 * time.Second), "127.0.0.1:34562"},
		{"Ready written after the rollback", now.Add(-4 * time.Second), false, now, "127.0.0.1:34561"},
		{"held release never stopped", now.Add(-time.Hour), true, time.Time{}, "127.0.0.1:34561"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c, applier := rollbackRig(t, tt.started, tt.notReady, tt.readyAt)
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := onlyUpstream(t, applier); got != tt.want {
				t.Errorf("dial = %s, want %s", got, tt.want)
			}
		})
	}
}

// F1-4: a rollback by digest gets a new container name. While it warms up,
// the held v1 container runs the same content and serves instead of v2.
func TestRollback_DifferentRef_PrefersHeldSameContent(t *testing.T) {
	now := time.Now()
	base := now.Add(-time.Hour)
	desired := store.DesiredService{
		Name: "web", Image: "img@sha256:aaa", ImageID: "sha256:idA", ImageIDRef: "img@sha256:aaa",
		Port: 80, Domains: []string{"web.example.com"},
	}
	rt := newFakeRuntime()
	target := application.ContainerName("web", application.NameImage(desired), "")
	rt.seedRunning(target, 34563)
	rt.containers[target].Image, rt.containers[target].ImageID, rt.containers[target].Created = desired.Image, "sha256:idA", now
	seedRelease(rt, "web", "img:v1", 34561, base)
	rt.containers[application.ContainerName("web", "img:v1", "")].ImageID = "sha256:idA"
	seedRelease(rt, "web", "img:v2", 34562, base.Add(3*time.Minute))
	rt.containers[application.ContainerName("web", "img:v2", "")].ImageID = "sha256:idB"
	st := &fakeStore{
		services:         []store.DesiredService{desired},
		notReadyServices: map[string]bool{"web": true},
		attempts: map[string][]store.DeployAttempt{"web": {
			attemptAt(desired.Image, now.Add(-5*time.Second)), attemptAt("img:v2", base.Add(3*time.Minute)), attemptAt("img:v1", base),
		}},
	}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := onlyUpstream(t, applier); got != "127.0.0.1:34561" {
		t.Errorf("dial = %s, want the held v1 container 127.0.0.1:34561", got)
	}
}

// A forward deploy keeps traffic on the serving release while the new one
// warms up, whatever image IDs the older releases carry.
func TestDeploy_NewContentWarming_StaysOnServingRelease(t *testing.T) {
	now := time.Now()
	base := now.Add(-time.Hour)
	desired := store.DesiredService{Name: "web", Image: "img:v3", Port: 80, Domains: []string{"web.example.com"}}
	rt := newFakeRuntime()
	seedRelease(rt, "web", "img:v3", 34563, now)
	seedRelease(rt, "web", "img:v2", 34562, base.Add(3*time.Minute))
	seedRelease(rt, "web", "img:v1", 34561, base)
	for tag, id := range map[string]string{"v3": "sha256:idC", "v2": "sha256:idB", "v1": "sha256:idA"} {
		rt.containers[application.ContainerName("web", "img:"+tag, "")].ImageID = id
	}
	st := &fakeStore{
		services:         []store.DesiredService{desired},
		notReadyServices: map[string]bool{"web": true},
		attempts: map[string][]store.DeployAttempt{"web": {
			attemptAt("img:v3", now.Add(-5*time.Second)), attemptAt("img:v2", base.Add(3*time.Minute)), attemptAt("img:v1", base),
		}},
	}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := onlyUpstream(t, applier); got != "127.0.0.1:34562" {
		t.Errorf("dial = %s, want the serving v2 release 127.0.0.1:34562", got)
	}
}

// A build that is still running must not pull traffic off the serving
// release just because its Ready condition predates the new attempt.
func TestDeploy_BuildInProgress_KeepsServingTarget(t *testing.T) {
	now := time.Now()
	base := now.Add(-time.Hour)
	desired := store.DesiredService{Name: "web", Image: "img:v2", Port: 80, Domains: []string{"web.example.com"}}
	fake := newFakeRuntime()
	seedRelease(fake, "web", "img:v2", 34562, base.Add(3*time.Minute))
	seedRelease(fake, "web", "img:v1", 34561, base)
	rt := &startedRuntime{fakeRuntime: fake, started: map[string]time.Time{
		application.ContainerName("web", "img:v2", ""): base.Add(3 * time.Minute),
	}}
	st := &fakeStore{
		services: []store.DesiredService{desired},
		attempts: map[string][]store.DeployAttempt{"web": {
			{Image: "img:v3", Status: store.DeployAttemptStatusRunning, StartedAt: now.Add(-time.Second)},
			attemptAt("img:v2", base.Add(3*time.Minute)), attemptAt("img:v1", base),
		}},
		readyAt: map[string]time.Time{"web": now.Add(-time.Minute)},
	}
	applier := &fakeApplier{}
	c := New(st, rt, applier, WithLogger(slog.New(slog.DiscardHandler)))
	if _, err := c.Reconcile(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := onlyUpstream(t, applier); got != "127.0.0.1:34562" {
		t.Errorf("dial = %s, want the serving v2 target 127.0.0.1:34562", got)
	}
}

// aliasedRuntime answers alias lookups by container name.
type aliasedRuntime struct {
	*startedRuntime
	aliases map[string][]string
}

func (r *aliasedRuntime) NetworkAliases(_ context.Context, _, id string) ([]string, error) {
	return r.aliases[id], nil
}

func (r *aliasedRuntime) NetworkConnectAliased(context.Context, string, string, []string) error {
	return nil
}

// A held release without its network names is about to be reconnected, which
// moves its published port, so a rollback keeps v2 serving until that is done.
func TestRollback_HeldReleaseWithoutNamesWaits(t *testing.T) {
	now := time.Now()
	v1, v2 := application.ContainerName("web", "img:v1", ""), application.ContainerName("web", "img:v2", "")
	for _, tt := range []struct {
		name, want string
		aliases    []string
		dropV2     bool
	}{
		{"names withheld", "127.0.0.1:34562", []string{"held.release"}, false},
		{"names restored", "127.0.0.1:34561", []string{"web"}, false},
		{"nothing else serves", "127.0.0.1:34561", []string{"held.release"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, applier := rollbackRig(t, now.Add(-time.Hour), true, time.Time{})
			rt := &aliasedRuntime{startedRuntime: c.runtime.(*startedRuntime), aliases: map[string][]string{"id1": tt.aliases}}
			c.runtime = rt
			c.store.(*fakeStore).services[0].AppID = "web"
			rt.containers[v1].ID = "id1"
			rt.containers[v1].Networks = []docker.ContainerNetwork{{Name: application.NetworkName("", "web")}}
			if tt.dropV2 {
				delete(rt.containers, v2)
			}
			if _, err := c.Reconcile(context.Background()); err != nil {
				t.Fatal(err)
			}
			if got := onlyUpstream(t, applier); got != tt.want {
				t.Errorf("dial = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestRollback_LoadBalancerWaitsForHeldReleaseNames(t *testing.T) {
	now := time.Now()
	for _, tt := range []struct{ alias, want string }{{"held.release", "127.0.0.1:34562"}, {"web", "127.0.0.1:34561"}} {
		c, _ := rollbackRig(t, now.Add(-time.Hour), true, time.Time{})
		rt := &aliasedRuntime{startedRuntime: c.runtime.(*startedRuntime), aliases: map[string][]string{"id1": {tt.alias}}}
		c.runtime = rt
		v1 := rt.containers[application.ContainerName("web", "img:v1", "")]
		v1.ID, v1.Networks = "id1", []docker.ContainerNetwork{{Name: application.NetworkName("", "web")}}
		svc := c.store.(*fakeStore).services[0]
		svc.AppID = "web"
		var dials []string
		for _, u := range c.discoverUpstreams(context.Background(), svc) {
			if u.Running {
				dials = append(dials, u.Dial)
			}
		}
		if len(dials) != 1 || dials[0] != tt.want {
			t.Errorf("alias %s: dials = %v, want %s", tt.alias, dials, tt.want)
		}
	}
}
