package application

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile"
	appspec "github.com/glincker/levelrail/internal/spec"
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
	via     docker.Runtime // what the controller talks to, rt unless a test puts a node in between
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
	h.id1, h.via = h.rt.containers[h.v1].ID, h.rt
	h.desired.AppID, h.desired.Image = "web", "img:v2"
	st := &historyStore{fakeStore: fakeStore{svc: h.desired}, attempts: []store.DeployAttempt{
		{ID: "d2", Image: "img:v2", Status: store.DeployAttemptStatusSucceeded},
		{ID: "d1", Image: "img:v1", Status: store.DeployAttemptStatusSucceeded},
	}}
	tracker := NewDrainTracker()
	tracker.moved("web", h.v1)
	h.pass = func() reconcile.Result {
		o := append(gateOptions(&fakeGateRecorder{}, 1, 0, drain), WithDrainTracker(tracker), WithPreviousReleaseHold(5*time.Minute))
		c := New("web", st, h.via, append(o, opts...)...)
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

// nodeRuntime is an aliasRuntime behind an agent: names are read and set
// through the node calls only.
type nodeRuntime struct {
	*fakeRuntime
	host     *aliasRuntime
	oldAgent bool
	readErr  error
	reads    int
}

func (r *nodeRuntime) NetworkDisconnect(ctx context.Context, network, id string, force bool) error {
	return r.host.NetworkDisconnect(ctx, network, id, force)
}

func (r *nodeRuntime) NodeNetworkAliasesSupported() bool { return !r.oldAgent }

func (r *nodeRuntime) NodeContainerNetworks(_ context.Context, id string) ([]docker.ContainerNetworkDetail, error) {
	r.reads++
	if r.readErr != nil {
		return nil, r.readErr
	}
	r.host.mu.Lock()
	defer r.host.mu.Unlock()
	var out []docker.ContainerNetworkDetail
	for _, cs := range r.host.containers {
		if cs.ID != id {
			continue
		}
		for _, n := range cs.Networks {
			out = append(out, docker.ContainerNetworkDetail{Name: n.Name, Aliases: r.host.aliases[id]})
		}
	}
	return out, nil
}

func (r *nodeRuntime) NodeNetworkConnectAliased(ctx context.Context, network, id string, aliases []string) error {
	return r.host.NetworkConnectAliased(ctx, network, id, aliases)
}

func (r *nodeRuntime) InspectContainerDetails(ctx context.Context, q docker.DetailQuery) ([]docker.ContainerDetail, error) {
	var out []docker.ContainerDetail
	for _, id := range q.IDs {
		networks, err := r.NodeContainerNetworks(ctx, id)
		if err != nil {
			return nil, err
		}
		out = append(out, docker.ContainerDetail{ID: id, Networks: networks})
	}
	return out, nil
}

// nodeHold is one held and one current release on a remote node.
func nodeHold(network string) (rt *nodeRuntime, held docker.ContainerState, current string) {
	host := &aliasRuntime{fakeRuntime: newFakeRuntime(0), aliases: map[string][]string{}}
	name := ContainerName("web", "img:v1", "")
	host.seed(name, true)
	host.containers[name].Networks = []docker.ContainerNetwork{{Name: network}}
	id := host.containers[name].ID
	host.aliases[id] = []string{"web"}
	return &nodeRuntime{fakeRuntime: host.fakeRuntime, host: host}, docker.ContainerState{ID: id, Name: name, Running: true}, ContainerName("web", "img:v2", "")
}

func TestHeldReleaseOnRemoteNode_LosesNameAndGetsItBack(t *testing.T) {
	ctx, desired := context.Background(), &store.DesiredService{Name: "web", AppID: "web", InternalDNSNames: []string{"api"}}
	rt, held, current := nodeHold(NetworkName("", "web"))
	c := New("web", &fakeStore{}, rt)
	withhold := func() error {
		return c.withholdNames(ctx, []docker.ContainerState{held}, nil, []string{current}, desired, true)
	}

	// The connect fails after the disconnect: the next pass has to finish it.
	rt.host.failNext = true
	if err := withhold(); err == nil {
		t.Fatal("want the failed reconnect reported")
	}
	for range 2 {
		if err := withhold(); err != nil {
			t.Fatal(err)
		}
	}
	if got := rt.host.aliases[held.ID]; !slices.Equal(got, []string{heldReleaseAlias}) || rt.host.reconnects != 1 {
		t.Fatalf("held aliases = %v after %d reconnects, want no service name after one", got, rt.host.reconnects)
	}
	if withheld, err := NameWithheld(ctx, rt, "web", held); err != nil || !withheld {
		t.Fatalf("NameWithheld() = %v, %v", withheld, err)
	}

	before := rt.reads
	if restored, err := c.restoreNames(ctx, held, desired); err != nil || !restored {
		t.Fatalf("restoreNames() = %v, %v", restored, err)
	}
	if rt.reads != before+1 {
		t.Errorf("restoring took %d reads from the agent, want 1", rt.reads-before)
	}
	if got := rt.host.aliases[held.ID]; !slices.Equal(got, []string{"web", "api"}) {
		t.Errorf("restored aliases = %v", got)
	}
	if restored, err := c.restoreNames(ctx, held, desired); err != nil || restored {
		t.Errorf("second restoreNames() = %v, %v, want a no-op", restored, err)
	}
}

func TestHeldReleaseOnRemoteNode_LeftAlone(t *testing.T) {
	desired := &store.DesiredService{Name: "web", AppID: "web"}
	for _, tc := range []struct {
		name, network string
		oldAgent      bool
		readErr       error
	}{
		{"older agent", NetworkName("", "web"), true, nil},
		{"networks unknown", NetworkName("", "web"), false, errors.New("node is slow")},
		{"host network", "host", false, nil},
		{"another app's network", NetworkName("", "other"), false, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rt, held, current := nodeHold(tc.network)
			rt.oldAgent, rt.readErr = tc.oldAgent, tc.readErr
			c := New("web", &fakeStore{}, rt)
			err := c.withholdNames(context.Background(), []docker.ContainerState{held}, nil, []string{current}, desired, true)
			if (err != nil) != (tc.readErr != nil) {
				t.Errorf("withholdNames() error = %v", err)
			}
			restored, err := c.restoreNames(context.Background(), held, desired)
			if restored || (err != nil) != (tc.readErr != nil) {
				t.Errorf("restoreNames() = %v, %v", restored, err)
			}
			if got := rt.host.aliases[held.ID]; !slices.Equal(got, []string{"web"}) || rt.host.reconnects != 0 {
				t.Errorf("aliases = %v, reconnects = %d, want it untouched", got, rt.host.reconnects)
			}
			if tc.oldAgent && rt.reads != 0 {
				t.Error("an older agent was asked")
			}
		})
	}
}

func readyReason(res reconcile.Result) string {
	for _, cond := range res.Conditions {
		if cond.Type == reconcile.ConditionTypeReady {
			return cond.Reason
		}
	}
	return ""
}

func TestRemoteNames_FailedReadOnlyBlocksARollback(t *testing.T) {
	h := newNameHold(t, 0)
	node := &nodeRuntime{fakeRuntime: h.rt.fakeRuntime, host: h.rt}
	h.via = node
	h.pass()
	h.clock = h.clock.Add(2 * time.Second)
	if h.pass(); !h.withheld() {
		t.Fatal("setup: names not withheld")
	}

	node.readErr = errors.New("node is slow")
	reads := node.reads
	if res := h.pass(); !isReady(res) || node.reads == reads {
		t.Fatalf("serving release: ready = %v (%s), reads = %d, want it ready after a failed read", isReady(res), readyReason(res), node.reads-reads)
	}

	h.desired.Image = "img:v1"
	if res := h.pass(); isReady(res) || readyReason(res) != reasonNameRestoreFailed {
		t.Fatalf("rollback target, failed read: ready = %v (%s)", isReady(res), readyReason(res))
	}
	node.readErr, h.rt.failNext = nil, true
	if res := h.pass(); isReady(res) || readyReason(res) != reasonNameRestoreFailed {
		t.Fatalf("rollback target, failed reconnect: ready = %v (%s)", isReady(res), readyReason(res))
	}
	if res := h.pass(); !isReady(res) || !slices.Contains(h.rt.aliases[h.id1], "web") {
		t.Fatalf("rollback target: ready = %v (%s), aliases = %v", isReady(res), readyReason(res), h.rt.aliases[h.id1])
	}
}

func TestRollbackOnAgentWithoutAliases_RecreatesAWithheldTarget(t *testing.T) {
	for _, tc := range []struct {
		name                 string
		namesBack            bool
		readErr              error
		wantReady, wantFresh bool
	}{
		{"names withheld", false, nil, true, true},
		{"names in place", true, nil, true, false},
		{"inspect fails", false, errors.New("node is slow"), false, false},
		{"agent cannot inspect", false, docker.ErrDetailUnsupported, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newNameHold(t, 0)
			for _, name := range []string{h.v1, h.v2} {
				h.rt.containers[name].Labels = map[string]string{appspec.InstanceLabelKey: "cp-1"}
			}
			node := &nodeRuntime{fakeRuntime: h.rt.fakeRuntime, host: h.rt}
			h.via = node
			h.pass()
			h.clock = h.clock.Add(2 * time.Second)
			if h.pass(); !h.withheld() {
				t.Fatal("setup: names not withheld")
			}

			node.oldAgent = true
			reads := node.reads
			if res := h.pass(); !isReady(res) || node.reads != reads {
				t.Fatalf("serving release: ready = %v, %d reads, want none", isReady(res), node.reads-reads)
			}
			if tc.namesBack {
				h.rt.aliases[h.id1] = []string{"web"}
			}
			node.readErr = tc.readErr
			h.desired.Image = "img:v1"
			res := h.pass()
			if isReady(res) != tc.wantReady {
				t.Fatalf("ready = %v (%s), want %v", isReady(res), readyReason(res), tc.wantReady)
			}
			cs := h.rt.containers[h.v1]
			if cs == nil || !cs.Running || (cs.ID != h.id1) != tc.wantFresh {
				t.Fatalf("rollback target = %+v, want a new container: %v", cs, tc.wantFresh)
			}
			id := cs.ID
			if h.pass(); h.rt.containers[h.v1].ID != id {
				t.Error("recreated again while nothing changed")
			}
		})
	}
}
