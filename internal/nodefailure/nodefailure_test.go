package nodefailure

import (
	"context"
	"errors"
	"io"
	"log/slog"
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
	return e.placed[name], nil
}
func (e *fakeExec) PickTarget(context.Context, Resource, string, bool) (string, error) {
	return "n2", nil
}
func (e *fakeExec) Place(_ context.Context, _, name, node string) error {
	if e.failNext {
		e.failNext = false
		return errors.New("boom")
	}
	e.placed[name] = node
	e.token[name]++
	return nil
}
func (e *fakeExec) Fence(_ context.Context, _, name, node string) error {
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
