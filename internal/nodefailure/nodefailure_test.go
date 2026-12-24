package nodefailure

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeStore struct {
	nodes  map[string]*store.Node
	policy store.NodeFailurePolicy
	state  map[string]*store.NodeFailureState
}

func (f *fakeStore) ListNodes(context.Context) ([]store.Node, error) {
	var out []store.Node
	for _, n := range f.nodes {
		out = append(out, *n)
	}
	return out, nil
}
func (f *fakeStore) GetNode(_ context.Context, id string) (*store.Node, error) {
	n := f.nodes[id]
	return n, nil
}
func (f *fakeStore) SetNodeSchedulable(_ context.Context, id string, v bool) error {
	f.nodes[id].Schedulable = v
	return nil
}
func (f *fakeStore) GetNodeFailurePolicy(context.Context, string) (store.NodeFailurePolicy, error) {
	return f.policy, nil
}
func (f *fakeStore) SetNodeFailurePolicy(context.Context, store.NodeFailurePolicy) error { return nil }
func (f *fakeStore) ListNodeFailureStates(context.Context) (map[string]store.NodeFailureState, error) {
	return nil, nil
}
func (f *fakeStore) GetNodeFailureState(_ context.Context, id string) (*store.NodeFailureState, error) {
	if s := f.state[id]; s != nil {
		c := *s
		c.Actions = append([]store.NodeFailureAction(nil), s.Actions...)
		return &c, nil
	}
	return nil, nil
}
func (f *fakeStore) SaveNodeFailureState(_ context.Context, s store.NodeFailureState) error {
	f.state[s.NodeID] = &s
	return nil
}
func (f *fakeStore) DeleteNodeFailureState(_ context.Context, id string) error {
	delete(f.state, id)
	return nil
}

type fakeExec struct {
	placed   map[string]string
	volumes  map[string][]string
	failNext bool
	fenced   []string
	token    map[string]uint64 // placement token, bumped by Place like UpdateServiceNode
	fenceTok map[string]uint64 // token read when Fence ran
	audits   int
	// onPlace replaces Place when set.
	onPlace func(name, node string) error
	onFence func()
}

func (e *fakeExec) IsLocal(string) bool { return false }
func (e *fakeExec) Resources(_ context.Context, nodeID string) ([]Resource, error) {
	var out []Resource
	for name, node := range e.placed {
		if node == nodeID {
			out = append(out, Resource{Kind: store.NodeMoveKindApp, Name: name, Volumes: e.volumes[name]})
		}
	}
	return out, nil
}
func (e *fakeExec) NodeOf(_ context.Context, _, name string) (string, error) {
	node, ok := e.placed[name]
	if !ok {
		return "", store.ErrServiceNotFound
	}
	return node, nil
}
func (e *fakeExec) PickTarget(context.Context, Resource, string, bool) (string, error) {
	return "n2", nil
}
func (e *fakeExec) Place(_ context.Context, _, name, node string) error {
	if e.onPlace != nil {
		return e.onPlace(name, node)
	}
	if e.failNext {
		e.failNext = false
		return errors.New("boom")
	}
	e.placed[name] = node
	e.token[name]++
	return nil
}
func (e *fakeExec) Fence(_ context.Context, _, name, node string) error {
	if e.onFence != nil {
		e.onFence()
	}
	e.fenced = append(e.fenced, name+"@"+node)
	e.fenceTok[name] = e.token[name]
	return nil
}
func (e *fakeExec) Audit(context.Context, string, string) { e.audits++ }

func setup(lastSeen time.Time) (*Controller, *fakeStore, *fakeExec, *time.Time) {
	now := lastSeen
	fs := &fakeStore{
		nodes:  map[string]*store.Node{"n1": {ID: "n1", Status: store.NodeStatusOnline, Schedulable: true, LastSeenAt: &lastSeen}},
		policy: store.NodeFailurePolicy{Mode: store.NodeFailureModeAuto},
		state:  map[string]*store.NodeFailureState{},
	}
	fe := &fakeExec{placed: map[string]string{"web": "n1", "db-app": "n1"}, volumes: map[string][]string{"db-app": {"data"}},
		token: map[string]uint64{"web": 1, "db-app": 1}, fenceTok: map[string]uint64{}}
	cfg := Config{Mode: store.NodeFailureModeOff, Grace: time.Minute, RecoveryHold: time.Minute, Interval: time.Second}
	c := New(fs, fe, cfg, slog.New(slog.NewTextHandler(io.Discard, nil)), WithClock(func() time.Time { return now }))
	return c, fs, fe, &now
}

func TestReschedulesStatelessOnlyAndRetriesHalfSuccess(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	ctx := context.Background()

	*now = seen.Add(30 * time.Second)
	c.Tick(ctx)
	if fs.state["n1"] != nil {
		t.Fatal("state created inside the grace period")
	}

	*now = seen.Add(2 * time.Minute)
	fe.failNext = true
	c.Tick(ctx)
	if fe.placed["web"] != "n1" {
		t.Fatal("failed placement must leave the app where it was")
	}
	c.Tick(ctx)
	if fe.placed["web"] != "n2" {
		t.Fatalf("retry after half-success should move the stateless app, got %q", fe.placed["web"])
	}
	if fe.placed["db-app"] != "n1" {
		t.Fatal("app with node-local volumes must never move automatically")
	}
	for _, a := range fs.state["n1"].Actions {
		if a.Name == "db-app" && a.Class != store.NodeFailureClassDecision {
			t.Fatalf("db-app class %s", a.Class)
		}
	}
}

func TestFencingOnReturnAndFlapHysteresis(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	ctx := context.Background()

	*now = seen.Add(2 * time.Minute)
	c.Tick(ctx)
	if fe.placed["web"] != "n2" {
		t.Fatal("expected reschedule")
	}

	back := *now
	fs.nodes["n1"].LastSeenAt = &back
	c.Tick(ctx)
	if len(fe.fenced) != 1 || fe.fenced[0] != "web@n1" {
		t.Fatalf("stale copy must be fenced when the node returns, got %v", fe.fenced)
	}
	if fs.state["n1"].Phase != store.NodeFailurePhaseRecovering {
		t.Fatalf("phase %s", fs.state["n1"].Phase)
	}

	*now = back.Add(2 * time.Minute)
	c.Tick(ctx)
	if fs.state["n1"].Phase != store.NodeFailurePhaseUnreachable {
		t.Fatal("a node that drops again during recovery goes back to unreachable")
	}
	if fe.placed["web"] != "n2" || len(fe.fenced) != 1 {
		t.Fatal("flapping must not move or fence anything twice")
	}

	again := *now
	fs.nodes["n1"].LastSeenAt = &again
	c.Tick(ctx)
	*now = again.Add(2 * time.Minute)
	fs.nodes["n1"].LastSeenAt = &[]time.Time{*now}[0]
	c.Tick(ctx)
	if fs.state["n1"] != nil || !fs.nodes["n1"].Schedulable {
		t.Fatal("state should clear and the node be uncordoned after the recovery hold")
	}
}

func TestFenceUsesTokenBumpedByPlace(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	ctx := context.Background()
	*now = seen.Add(2 * time.Minute)
	c.Tick(ctx)
	back := *now
	fs.nodes["n1"].LastSeenAt = &back
	c.Tick(ctx)
	if fe.token["web"] != 2 {
		t.Fatalf("place must bump the token once, got %d", fe.token["web"])
	}
	if fe.fenceTok["web"] <= 1 {
		t.Fatalf("fence must carry a token above the pre-move one, got %d", fe.fenceTok["web"])
	}
}

func TestFailingDeciderFreezesNode(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	*now = seen.Add(2 * time.Minute)
	boom := errors.New("down")
	c.judge = func(context.Context, Facts) (Verdict, error) { return Verdict{}, boom }
	c.Tick(context.Background())
	if fs.state["n1"] != nil || fe.placed["web"] != "n1" {
		t.Fatal("a failing judge must leave the node untouched")
	}
	c.judge = func(_ context.Context, f Facts) (Verdict, error) { return Judge(f), nil }
	c.plan = func(context.Context, string, []Resource) ([]Step, error) { return nil, boom }
	c.Tick(context.Background())
	if fs.state["n1"] != nil && len(fs.state["n1"].Actions) != 0 || fe.placed["web"] != "n1" {
		t.Fatal("a failing planner must not classify or move anything")
	}
}

func TestClassifyFollowsPlanOrder(t *testing.T) {
	c := &Controller{plan: func(_ context.Context, _ string, _ []Resource) ([]Step, error) {
		return []Step{{Kind: "app", Name: "b", Class: store.NodeFailureClassReschedule}, {Kind: "app", Name: "a", Class: store.NodeFailureClassDecision}}, nil
	}}
	got, err := c.classify(context.Background(), "n", []Resource{{Kind: "app", Name: "a"}, {Kind: "app", Name: "b"}})
	if err != nil || len(got) != 2 || got[0].Name != "b" || got[1].Name != "a" {
		t.Fatalf("got %+v err %v", got, err)
	}
}

func TestUndecidedActionIsJudgedAgain(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, _, fe, now := setup(seen)
	room := false
	c.plan = func(_ context.Context, _ string, rs []Resource) ([]Step, error) {
		steps := ClassifyAll(rs)
		for i := range steps {
			if !room {
				steps[i].Class = store.NodeFailureClassDecision
			}
		}
		return steps, nil
	}
	*now = seen.Add(2 * time.Minute)
	c.Tick(context.Background())
	if fe.placed["web"] != "n1" {
		t.Fatal("nothing should move while there is no room")
	}
	room = true
	c.Tick(context.Background())
	if fe.placed["web"] != "n2" {
		t.Fatalf("web should move once room appears, got %q", fe.placed["web"])
	}
}

func TestControlPlaneDowntimeIsNotANodeOutage(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	c.started = seen.Add(time.Hour)
	*now = c.started
	c.Tick(context.Background())
	if fs.state["n1"] != nil || fe.placed["web"] != "n1" {
		t.Fatal("a control plane that just started must give nodes a full grace period to report")
	}
	*now = c.started.Add(2 * time.Minute)
	c.Tick(context.Background())
	if fe.placed["web"] != "n2" {
		t.Fatal("a node still silent after the grace period must be handled")
	}
}

func TestRestartBetweenPlaceAndSaveStillFences(t *testing.T) {
	for _, tt := range []struct {
		name          string
		tickWhileDown bool
		placed        string
		fenced        int
	}{
		{"node stays down first", true, "n2", 1},
		{"node returns first", false, "n2", 1},
		{"never placed", false, "n1", 0},
	} {
		t.Run(tt.name, func(t *testing.T) {
			seen := time.Unix(1000, 0)
			c, fs, fe, now := setup(seen)
			fe.placed["web"] = tt.placed
			fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: store.NodeFailurePhaseUnreachable, Actions: []store.NodeFailureAction{
				{Kind: store.NodeMoveKindApp, Name: "web", Class: store.NodeFailureClassReschedule, Status: store.NodeFailureActionMoving, Target: "n2"},
			}}
			*now = seen.Add(2 * time.Minute)
			if tt.tickWhileDown {
				c.Tick(context.Background())
			}
			back := *now
			fs.nodes["n1"].LastSeenAt = &back
			c.Tick(context.Background())
			if len(fe.fenced) != tt.fenced || fe.placed["web"] != tt.placed {
				t.Fatalf("fenced %v, web on %s", fe.fenced, fe.placed["web"])
			}
		})
	}
}

func TestAppPutBackIsMovedWhenTheNodeFailsAgain(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: store.NodeFailurePhaseRecovering, Actions: []store.NodeFailureAction{
		{Kind: store.NodeMoveKindApp, Name: "web", Class: store.NodeFailureClassReschedule, Status: store.NodeFailureActionFenced},
	}}
	*now = seen.Add(2 * time.Minute)
	c.Tick(context.Background())
	if fe.placed["web"] != "n2" {
		t.Fatalf("web on %s, want it moved off the node that failed again", fe.placed["web"])
	}
}

// A move record is what fences the old copy later, so no decision or placing error may erase it.
func TestResolveNeverLosesAMoveRecord(t *testing.T) {
	boom := errors.New("has copies")
	for _, tt := range []struct {
		name     string
		status   string
		placed   string
		commits  bool // the first Place takes effect although it reports an error
		action   string
		wantErr  error
		wantNode string
	}{
		{"restore after a move", store.NodeFailureActionMoved, "n2", false, ResolveRestore, ErrAlreadyMoved, "n2"},
		{"wait after a move", store.NodeFailureActionMoved, "n2", false, ResolveWait, ErrAlreadyMoved, "n2"},
		{"restore after fencing", store.NodeFailureActionFenced, "n2", false, ResolveRestore, ErrAlreadyMoved, "n2"},
		{"wait on an unsaved move", store.NodeFailureActionMoving, "n2", false, ResolveWait, ErrAlreadyMoved, "n2"},
		{"placing failed but took effect", store.NodeFailureActionPending, "n1", true, ResolveRestore, nil, "n3"},
		{"placing failed", store.NodeFailureActionPending, "n1", false, ResolveRestore, boom, "n1"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			seen := time.Unix(1000, 0)
			c, fs, fe, now := setup(seen)
			ctx := context.Background()
			fe.placed["db-app"] = tt.placed
			fe.onPlace = func(name, node string) error {
				if tt.commits {
					fe.placed[name] = node
				}
				return boom
			}
			fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: store.NodeFailurePhaseLost, Actions: []store.NodeFailureAction{
				{Kind: store.NodeMoveKindApp, Name: "db-app", Class: store.NodeFailureClassDecision, Status: tt.status, Target: "n2"},
			}}
			*now = seen.Add(2 * time.Minute)
			fs.nodes["n1"].Status = store.NodeStatusOffline
			if _, err := c.Resolve(ctx, "n1", store.NodeMoveKindApp, "db-app", tt.action, "n3"); !errors.Is(err, tt.wantErr) {
				t.Fatalf("err = %v, want %v", err, tt.wantErr)
			}
			if fe.placed["db-app"] != tt.wantNode {
				t.Fatalf("placed on %s, want %s", fe.placed["db-app"], tt.wantNode)
			}
			c.Tick(ctx)
			back := *now
			fs.nodes["n1"].LastSeenAt = &back
			c.Tick(ctx)
			fenced := slices.Contains(fe.fenced, "db-app@n1") || tt.status == store.NodeFailureActionFenced
			if fenced != (tt.wantNode != "n1") {
				t.Fatalf("fenced %v with the resource on %s", fe.fenced, tt.wantNode)
			}
		})
	}
}

func TestStateChangesAreSerialized(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	*now = seen.Add(2 * time.Minute)
	placing, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	fe.onPlace = func(name, node string) error {
		close(placing)
		<-release
		fe.placed[name] = node
		return nil
	}
	go func() {
		defer close(done)
		c.Tick(context.Background())
	}()
	<-placing
	// Tick is in the middle of a move: both requests must wait, and give up with their own context.
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	_, resolveErr := c.Resolve(gone, "n1", store.NodeMoveKindApp, "db-app", ResolveWait, "")
	_, lostErr := c.MarkLost(gone, "n1", false)
	close(release)
	<-done
	if !errors.Is(resolveErr, context.Canceled) || !errors.Is(lostErr, context.Canceled) {
		t.Fatalf("resolve = %v, lost = %v, want both to wait for the running tick", resolveErr, lostErr)
	}
	if _, err := c.Resolve(context.Background(), "n1", store.NodeMoveKindApp, "db-app", ResolveWait, ""); err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, a := range fs.state["n1"].Actions {
		got[a.Name] = a.Status
	}
	if got["web"] != store.NodeFailureActionMoved || got["db-app"] != store.NodeFailureActionWaiting {
		t.Fatalf("actions = %v, want the move and the decision both kept", got)
	}
}

func TestStartupGraceHoldsNodesMarkedBeforeTheRestart(t *testing.T) {
	for _, phase := range []string{store.NodeFailurePhaseUnreachable, store.NodeFailurePhaseLost, store.NodeFailurePhaseRecovering} {
		t.Run(phase, func(t *testing.T) {
			seen := time.Unix(1000, 0)
			c, fs, fe, now := setup(seen)
			fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: phase, UnreachableAt: seen}
			c.started = seen.Add(time.Hour)
			*now = c.started.Add(30 * time.Second)
			c.Tick(context.Background())
			if fe.placed["web"] != "n1" {
				t.Fatal("nothing may move before the node had time to reconnect")
			}
			*now = c.started.Add(2 * time.Minute)
			c.Tick(context.Background())
			if fe.placed["web"] != "n2" {
				t.Fatal("a node still silent after the grace period must be handled")
			}
		})
	}
}

func TestRestoreIsRefusedOnceTheNodeIsBack(t *testing.T) {
	for _, tt := range []struct {
		name   string
		status store.NodeStatus
		silent time.Duration
	}{
		{"heartbeat before the next tick", store.NodeStatusOffline, time.Second},
		{"connected, last seen not written yet", store.NodeStatusOnline, 2 * time.Minute},
	} {
		t.Run(tt.name, func(t *testing.T) {
			seen := time.Unix(1000, 0)
			c, fs, fe, now := setup(seen)
			fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: store.NodeFailurePhaseLost, Actions: []store.NodeFailureAction{
				{Kind: store.NodeMoveKindApp, Name: "db-app", Class: store.NodeFailureClassDecision, Status: store.NodeFailureActionPending},
			}}
			fs.nodes["n1"].Status = tt.status
			*now = seen.Add(tt.silent)
			_, err := c.Resolve(context.Background(), "n1", store.NodeMoveKindApp, "db-app", ResolveRestore, "n2")
			if !errors.Is(err, ErrNodeHealthy) || fe.placed["db-app"] != "n1" {
				t.Fatalf("err = %v, placed on %s", err, fe.placed["db-app"])
			}
		})
	}
}

// Stopping a stale copy can take many minutes, so other nodes stay operable meanwhile, but nothing
// may be placed where it is being stopped.
func TestSlowFenceDoesNotBlockOperators(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	ctx := context.Background()
	*now = seen.Add(2 * time.Minute)
	back := *now
	fs.nodes["n1"].LastSeenAt = &back
	fs.nodes["n2"] = &store.Node{ID: "n2", Status: store.NodeStatusOffline, LastSeenAt: &seen}
	fe.placed = map[string]string{"web": "n2", "other": "n2"}
	fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: store.NodeFailurePhaseUnreachable, Actions: []store.NodeFailureAction{
		{Kind: store.NodeMoveKindApp, Name: "web", Class: store.NodeFailureClassReschedule, Status: store.NodeFailureActionMoved, Target: "n2"},
	}}
	fs.state["n2"] = &store.NodeFailureState{NodeID: "n2", Phase: store.NodeFailurePhaseUnreachable, Actions: []store.NodeFailureAction{
		{Kind: store.NodeMoveKindApp, Name: "web", Class: store.NodeFailureClassDecision, Status: store.NodeFailureActionPending},
		{Kind: store.NodeMoveKindApp, Name: "other", Class: store.NodeFailureClassDecision, Status: store.NodeFailureActionPending},
	}}
	fe.onFence = func() {
		wait, cancel := context.WithTimeout(ctx, 5*time.Second)
		defer cancel()
		if _, err := c.Resolve(wait, "n2", store.NodeMoveKindApp, "other", ResolveRestore, "n1"); err != nil {
			t.Errorf("restore of another app = %v, want it to go through", err)
		}
		if _, err := c.Resolve(wait, "n2", store.NodeMoveKindApp, "web", ResolveRestore, "n1"); !errors.Is(err, ErrStillStopping) {
			t.Errorf("restore onto the node being fenced = %v, want ErrStillStopping", err)
		}
	}
	if err := c.tickNode(ctx, "n1"); err != nil {
		t.Fatal(err)
	}
	if got := fs.state["n1"].Actions[0].Status; got != store.NodeFailureActionFenced || fe.placed["web"] != "n2" || fe.placed["other"] != "n1" {
		t.Fatalf("web is %s, placed %v", got, fe.placed)
	}
	if _, err := c.Resolve(ctx, "n2", store.NodeMoveKindApp, "web", ResolveRestore, "n1"); err != nil {
		t.Fatalf("restore after the stop finished = %v", err)
	}
}

func TestDeletedAppDoesNotKeepTheNodeCordoned(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, fe, now := setup(seen)
	delete(fe.placed, "web")
	fs.nodes["n1"].Schedulable = false
	fs.state["n1"] = &store.NodeFailureState{NodeID: "n1", Phase: store.NodeFailurePhaseUnreachable, CordonedByUs: true, Actions: []store.NodeFailureAction{
		{Kind: store.NodeMoveKindApp, Name: "web", Class: store.NodeFailureClassReschedule, Status: store.NodeFailureActionMoving, Target: "n2"},
	}}
	c.Tick(context.Background())
	*now = seen.Add(2 * time.Minute)
	fs.nodes["n1"].LastSeenAt = &[]time.Time{*now}[0]
	c.Tick(context.Background())
	if fs.state["n1"] != nil || !fs.nodes["n1"].Schedulable || !slices.Contains(fe.fenced, "web@n1") {
		t.Fatalf("state %+v, fenced %v, want the leftover stopped and the node cleared", fs.state["n1"], fe.fenced)
	}
}

func TestRecoveredNodeIsOpenedThroughTheGuard(t *testing.T) {
	seen := time.Unix(1000, 0)
	c, fs, _, now := setup(seen)
	var asked []string
	// The guard keeps the node closed without an error, as for a server that is being deleted.
	WithReopen(func(_ context.Context, nodeID string) error {
		asked = append(asked, nodeID)
		return nil
	})(c)
	ctx := context.Background()
	*now = seen.Add(2 * time.Minute)
	c.Tick(ctx)
	back := *now
	fs.nodes["n1"].LastSeenAt = &back
	c.Tick(ctx)
	*now = back.Add(2 * time.Minute)
	again := *now
	fs.nodes["n1"].LastSeenAt = &again
	c.Tick(ctx)
	if len(asked) != 1 || asked[0] != "n1" || fs.nodes["n1"].Schedulable || fs.state["n1"] != nil {
		t.Fatalf("asked %v, schedulable %v, state %+v, want one guarded reopen and the failure cleared", asked, fs.nodes["n1"].Schedulable, fs.state["n1"])
	}
}
