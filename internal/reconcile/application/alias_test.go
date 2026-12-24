package application

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	"github.com/glincker/levelrail/internal/store"
)

// aliasRuntime keeps endpoint aliases per container ID and drops them on disconnect, as Docker does.
type aliasRuntime struct {
	*fakeRuntime
	aliases    map[string][]string
	reconnects int
	failNext   bool
}

func (r *aliasRuntime) NetworkAliases(_ context.Context, _, id string) ([]string, error) {
	return r.aliases[id], nil
}

func (r *aliasRuntime) setNetworks(id string, nets []docker.ContainerNetwork) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, cs := range r.containers {
		if cs.ID == id {
			cs.Networks = nets
		}
	}
}

func (r *aliasRuntime) NetworkDisconnect(_ context.Context, _, id string, _ bool) error {
	delete(r.aliases, id)
	r.setNetworks(id, nil)
	return nil
}

func (r *aliasRuntime) NetworkConnectAliased(_ context.Context, network, id string, aliases []string) error {
	if r.failNext {
		r.failNext = false
		return errors.New("docker daemon unavailable")
	}
	r.reconnects++
	r.aliases[id] = aliases
	r.setNetworks(id, []docker.ContainerNetwork{{Name: network}})
	return nil
}

// A held release answers to its service name while it drains, then not until a
// rollback makes it current again, whatever step was interrupted.
func TestHeldRelease_LosesNameAfterDrainAndGetsItBackOnRollback(t *testing.T) {
	srv := alwaysHealthy()
	defer srv.Close()
	rt := &aliasRuntime{fakeRuntime: newFakeRuntime(serverPort(t, srv)), aliases: map[string][]string{}}
	v1, v2 := ContainerName("web", "img:v1", ""), ContainerName("web", "img:v2", "")
	now := time.Now()
	for i, name := range []string{v1, v2} {
		rt.seed(name, true)
		cs := rt.containers[name]
		cs.Created = now.Add(time.Duration(i-1) * time.Hour)
		cs.Networks = []docker.ContainerNetwork{{Name: NetworkName("", "web")}}
		rt.aliases[cs.ID] = []string{"web"}
		rt.setExitState(name, &docker.ExitState{Running: true})
	}
	id1, id2 := rt.containers[v1].ID, rt.containers[v2].ID
	tracker := NewDrainTracker()
	tracker.moved("web", v1)
	desired := gateDesiredTolerant()
	desired.AppID, desired.Image, desired.InternalDNSNames = "web", "img:v2", []string{"api"}
	st := &fakeStore{svc: desired}
	clock := now
	pass := func(wantErr bool) reconcile.Result {
		t.Helper()
		opts := append(gateOptions(&fakeGateRecorder{}, 1, 0, 15*time.Second), WithDrainTracker(tracker), WithPreviousReleaseHold(5*time.Minute))
		c := New("web", st, rt, opts...)
		c.now = func() time.Time { return clock }
		res, err := c.Reconcile(context.Background())
		if (err != nil) != wantErr {
			t.Fatalf("Reconcile() error = %v, want error %v", err, wantErr)
		}
		return res
	}

	pass(false)
	if !slices.Contains(rt.aliases[id1], "web") || rt.reconnects != 0 {
		t.Fatalf("draining release aliases = %v, reconnects %d, want it untouched", rt.aliases[id1], rt.reconnects)
	}

	clock = now.Add(time.Minute)
	rt.failNext = true
	pass(true)
	pass(false)
	pass(false)
	if slices.Contains(rt.aliases[id1], "web") || rt.reconnects != 1 {
		t.Fatalf("held release aliases = %v, reconnects %d, want no service name after one reconnect", rt.aliases[id1], rt.reconnects)
	}
	if withheld, err := NameWithheld(context.Background(), rt, "web", *rt.containers[v1]); err != nil || !withheld {
		t.Fatalf("NameWithheld() = %v, %v", withheld, err)
	}
	if !slices.Equal(rt.aliases[id2], []string{"web"}) || !rt.containers[v1].Running {
		t.Fatalf("current aliases = %v, held running = %v", rt.aliases[id2], rt.containers[v1].Running)
	}

	desired.Image = "img:v1"
	rt.failNext = true
	pass(true)
	if res := pass(false); res.RequeueAfter == 0 {
		t.Error("want a prompt requeue so ingress follows the rollback")
	}
	if res := pass(false); res.RequeueAfter != 0 {
		t.Error("want no requeue once settled")
	}
	if !slices.Equal(rt.aliases[id1], []string{"web", "api"}) || rt.containers[v1].ID != id1 {
		t.Errorf("rollback target aliases = %v, want its names back on the same container", rt.aliases[id1])
	}
}

func TestWithholdNames_LeavesOtherContainersAlone(t *testing.T) {
	rt := &aliasRuntime{fakeRuntime: newFakeRuntime(0), aliases: map[string][]string{}}
	desired := &store.DesiredService{Name: "web", AppID: "web"}
	cur, old := ContainerName("web", "img:v2", ""), ContainerName("web", "img:v1", "")
	for _, network := range []string{"host", "bridge", NetworkName("", "other")} {
		all := []docker.ContainerState{{ID: "1", Name: old, Running: true, Networks: []docker.ContainerNetwork{{Name: network}}}}
		if err := New("web", &fakeStore{}, rt).withholdNames(context.Background(), all, nil, []string{cur}, desired, true); err != nil || rt.reconnects != 0 {
			t.Errorf("%s: reconnects = %d, err = %v", network, rt.reconnects, err)
		}
	}
}

// nameHold is a two release setup: v2 is current, v1 is held next to it.
type nameHold struct {
	rt      *aliasRuntime
	v1, v2  string
	id1     string
	desired *store.DesiredService
	clock   time.Time
	pass    func() reconcile.Result
}

func newNameHold(t *testing.T, drain time.Duration, opts ...Option) *nameHold {
	t.Helper()
	srv := alwaysHealthy()
	t.Cleanup(srv.Close)
	h := &nameHold{
		rt: &aliasRuntime{fakeRuntime: newFakeRuntime(serverPort(t, srv)), aliases: map[string][]string{}},
		v1: ContainerName("web", "img:v1", ""), v2: ContainerName("web", "img:v2", ""),
		desired: gateDesiredTolerant(), clock: time.Now(),
	}
	for i, name := range []string{h.v1, h.v2} {
		h.rt.seed(name, true)
		cs := h.rt.containers[name]
		cs.Image = []string{"img:v1", "img:v2"}[i]
		cs.Created = h.clock.Add(time.Duration(i-1) * time.Hour)
		cs.Networks = []docker.ContainerNetwork{{Name: NetworkName("", "web")}}
		h.rt.aliases[cs.ID] = []string{"web"}
		h.rt.setExitState(name, &docker.ExitState{Running: true})
	}
	h.id1 = h.rt.containers[h.v1].ID
	h.desired.AppID, h.desired.Image = "web", "img:v2"
	st := &historyStore{fakeStore: fakeStore{svc: h.desired}, attempts: []store.DeployAttempt{
		{ID: "d2", Image: "img:v2", Status: store.DeployAttemptStatusSucceeded},
		{ID: "d1", Image: "img:v1", Status: store.DeployAttemptStatusSucceeded},
	}}
	tracker := NewDrainTracker()
	tracker.moved("web", h.v1)
	h.pass = func() reconcile.Result {
		o := append(gateOptions(&fakeGateRecorder{}, 1, 0, drain), WithDrainTracker(tracker), WithPreviousReleaseHold(5*time.Minute))
		c := New("web", st, h.rt, append(o, opts...)...)
		c.now = func() time.Time { return h.clock }
		res, _ := c.Reconcile(context.Background())
		return res
	}
	return h
}

func (h *nameHold) withheld() bool { return slices.Contains(h.rt.aliases[h.id1], heldReleaseAlias) }

// With no drain, the old port must stay put until ingress has left it.
func TestWithholdNames_WaitsForIngressAfterCutoverWithoutDrain(t *testing.T) {
	h := newNameHold(t, 0)
	if res := h.pass(); h.rt.reconnects != 0 || res.RequeueAfter == 0 {
		t.Fatalf("cutover pass: reconnects = %d, RequeueAfter = %v, want 0 and a prompt requeue", h.rt.reconnects, res.RequeueAfter)
	}
	if h.pass(); h.rt.reconnects != 0 {
		t.Fatal("a pass right behind the cutover moved the old port")
	}
	h.clock = h.clock.Add(2 * time.Second)
	if res := h.pass(); !h.withheld() || res.RequeueAfter != 0 {
		t.Fatalf("later pass: withheld = %v, RequeueAfter = %v", h.withheld(), res.RequeueAfter)
	}
}

func TestHeldRelease_AnswersToItsNameWhileCurrentIsDown(t *testing.T) {
	for _, tc := range []struct {
		name        string
		heldRunning bool
	}{{"held release running", true}, {"held release revived", false}} {
		t.Run(tc.name, func(t *testing.T) {
			h := newNameHold(t, 0)
			h.pass()
			h.clock = h.clock.Add(2 * time.Second)
			if h.pass(); !h.withheld() {
				t.Fatal("setup: names not withheld")
			}
			h.rt.containers[h.v1].Running = tc.heldRunning
			h.rt.createErr = errors.New("boom")
			delete(h.rt.containers, h.v2)
			res := h.pass()
			if !slices.Contains(h.rt.aliases[h.id1], "web") || !h.rt.containers[h.v1].Running {
				t.Fatalf("fallback aliases = %v, running = %v", h.rt.aliases[h.id1], h.rt.containers[h.v1].Running)
			}
			if tc.heldRunning && (res.RequeueAfter == 0 || res.KeyOnly) {
				t.Errorf("RequeueAfter = %v, KeyOnly = %v, want a pass that includes ingress", res.RequeueAfter, res.KeyOnly)
			}
			before := h.rt.reconnects
			if h.pass(); h.rt.reconnects != before {
				t.Error("reconnected again while nothing changed")
			}
			h.rt.createErr = nil
			h.clock = h.clock.Add(time.Minute)
			if h.pass(); h.withheld() {
				t.Error("names taken away in the pass that recovered, before ingress moved back")
			}
		})
	}
}

func TestReconnectAs_DropsThePassSnapshot(t *testing.T) {
	rt := &aliasRuntime{fakeRuntime: newFakeRuntime(0), aliases: map[string][]string{}}
	rt.seed("web-1", true)
	c := New("web", &fakeStore{}, rt, WithPassSnapshot(NewPassSnapshot(time.Minute), "local"))
	ctx, network := context.Background(), NetworkName("", "web")
	all, err := c.listPrefix(ctx, "web-")
	if err != nil || len(all) != 1 {
		t.Fatalf("listPrefix() = %v, %v", all, err)
	}
	if err := c.reconnectAs(ctx, rt, network, all[0], []string{"web"}); err != nil {
		t.Fatal(err)
	}
	if all, _ = c.listPrefix(ctx, "web-"); len(all) != 1 || !onNetwork(all[0], network) {
		t.Errorf("listing after a reconnect = %+v, want the new network", all)
	}
}
