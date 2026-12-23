package nodemaint

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/store"
)

type fakeStore struct {
	rows map[string]store.NodeMaintenance
}

func (f *fakeStore) InsertNodeMaintenance(_ context.Context, w store.NodeMaintenance) (store.NodeMaintenance, error) {
	f.rows[w.ID] = w
	return w, nil
}
func (f *fakeStore) ListNodeMaintenance(context.Context, string) ([]store.NodeMaintenance, error) {
	out := []store.NodeMaintenance{}
	for _, w := range f.rows {
		out = append(out, w)
	}
	return out, nil
}
func (f *fakeStore) GetNodeMaintenance(_ context.Context, id string) (store.NodeMaintenance, error) {
	w, ok := f.rows[id]
	if !ok {
		return w, store.ErrNodeMaintenanceNotFound
	}
	return w, nil
}
func (f *fakeStore) SaveNodeMaintenanceProgress(_ context.Context, w store.NodeMaintenance) error {
	f.rows[w.ID] = w
	return nil
}
func (f *fakeStore) DeleteNodeMaintenance(_ context.Context, id string) error {
	delete(f.rows, id)
	return nil
}

type fakeNodes struct{ schedulable bool }

func (f *fakeNodes) GetNode(context.Context, string) (*store.Node, error) {
	return &store.Node{ID: "n1", Schedulable: f.schedulable}, nil
}
func (f *fakeNodes) SetNodeSchedulable(_ context.Context, _ string, s bool) error {
	f.schedulable = s
	return nil
}

type fakeAlerts struct{ windows map[string]time.Time }

func (f *fakeAlerts) Mute(_ context.Context, id, _ string, _, until time.Time) error {
	f.windows[id] = until
	return nil
}
func (f *fakeAlerts) Unmute(_ context.Context, id string) error {
	delete(f.windows, id)
	return nil
}

type fakeDrainer struct {
	calls int
	err   error
}

func (f *fakeDrainer) StartNodeDrain(context.Context, store.NodeMaintenance) error {
	f.calls++
	return f.err
}

func setup(schedulable, weekly, drain bool) (*Manager, *fakeStore, *fakeNodes, *fakeAlerts, *fakeDrainer, *time.Time) {
	t0 := time.Date(2030, 1, 7, 10, 0, 0, 0, time.UTC)
	now := t0
	st := &fakeStore{rows: map[string]store.NodeMaintenance{"w1": {ID: "w1", NodeID: "n1", StartsAt: t0.Add(time.Hour), EndsAt: t0.Add(2 * time.Hour),
		Weekly: weekly, Drain: drain, State: store.NodeMaintenancePending}}}
	nodes, al, dr := &fakeNodes{schedulable: schedulable}, &fakeAlerts{windows: map[string]time.Time{}}, &fakeDrainer{}
	return &Manager{Store: st, Nodes: nodes, Alerts: al, Drainer: dr, Now: func() time.Time { return now }}, st, nodes, al, dr, &now
}

func TestWindowCordonsMutesAndLifts(t *testing.T) {
	m, st, nodes, al, dr, now := setup(true, false, true)
	ctx := t.Context()
	if err := m.Tick(ctx); err != nil || !nodes.schedulable || len(al.windows) != 0 {
		t.Fatalf("before start: %v", err)
	}
	*now = now.Add(90 * time.Minute)
	for range 3 {
		if err := m.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if nodes.schedulable || len(al.windows) != 1 || dr.calls != 1 {
		t.Fatalf("during: schedulable=%v alerts=%d drains=%d", nodes.schedulable, len(al.windows), dr.calls)
	}
	if !al.windows["mwn_w1"].After(*now) {
		t.Fatal("alert mute must reach past now")
	}
	*now = now.Add(time.Hour)
	if err := m.Tick(ctx); err != nil || !nodes.schedulable || len(al.windows) != 0 || len(st.rows) != 0 {
		t.Fatalf("after end: %v schedulable=%v", err, nodes.schedulable)
	}
}

func TestWindowKeepsOperatorCordon(t *testing.T) {
	m, _, nodes, _, _, now := setup(false, false, false)
	*now = now.Add(90 * time.Minute)
	ctx := t.Context()
	_ = m.Tick(ctx)
	*now = now.Add(time.Hour)
	_ = m.Tick(ctx)
	if nodes.schedulable {
		t.Fatal("a cordon the window did not set must stay")
	}
}

func TestWeeklyWindowRollsAfterRestartGap(t *testing.T) {
	m, st, nodes, _, _, now := setup(true, true, false)
	ctx := t.Context()
	*now = now.Add(90 * time.Minute)
	_ = m.Tick(ctx)
	*now = now.Add(15 * 24 * time.Hour)
	if err := m.Tick(ctx); err != nil || !nodes.schedulable {
		t.Fatalf("tick: %v schedulable=%v", err, nodes.schedulable)
	}
	w := st.rows["w1"]
	if w.State != store.NodeMaintenancePending || !w.EndsAt.After(*now) || w.Cordoned {
		t.Fatalf("not rolled: %+v", w)
	}
}

func TestCancelActiveWindowLifts(t *testing.T) {
	m, st, nodes, al, _, now := setup(true, true, false)
	ctx := t.Context()
	*now = now.Add(90 * time.Minute)
	_ = m.Tick(ctx)
	if err := m.Cancel(ctx, "w1"); err != nil || !nodes.schedulable || len(al.windows) != 0 || len(st.rows) != 0 {
		t.Fatalf("cancel: %v", err)
	}
}

func TestRefusedDrainIsNotRetried(t *testing.T) {
	m, st, _, _, dr, now := setup(true, false, true)
	dr.err = fmt.Errorf("%w: creator lost access", ErrDrainDenied)
	*now = now.Add(90 * time.Minute)
	ctx := t.Context()
	for range 2 {
		if err := m.Tick(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if dr.calls != 1 || !st.rows["w1"].DrainStarted {
		t.Fatalf("calls=%d row=%+v", dr.calls, st.rows["w1"])
	}
}
