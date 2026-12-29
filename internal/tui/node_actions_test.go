package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func (f *fakeAPI) CordonNode(_ context.Context, id string) error { return f.record("cordon " + id) }
func (f *fakeAPI) UncordonNode(_ context.Context, id string) error {
	return f.record("uncordon " + id)
}

func TestNodeCordonAndUncordonNeedTheTypedName(t *testing.T) {
	for k, want := range map[string]string{"x": "cordon node_1", "o": "uncordon node_1"} {
		api := newFake()
		api.slow.Nodes[0].ID = "node_1"
		m, _ := press(newTestModel(t, api, false), "4", k)
		if m.mode != modeConfirm {
			t.Fatalf("%s: mode = %v, want the confirmation", k, m.mode)
		}
		m = typeText(m, "n1")
		_, cmd := press(m, "enter")
		if cmd == nil {
			t.Fatalf("%s: confirmed action ran nothing", k)
		}
		cmd()
		if !slices.Equal(api.calls, []string{want}) {
			t.Errorf("%s: calls = %v, want %q", k, api.calls, want)
		}
	}
}

func TestNodeActionsReadOnly(t *testing.T) {
	m, _ := press(newTestModel(t, newFake(), true), "4", "x")
	if m.mode == modeConfirm || !strings.Contains(m.notice, readOnlyNotice) {
		t.Errorf("read-only cordon: mode = %v notice = %q", m.mode, m.notice)
	}
}

func (f *fakeAPI) DrainPlan(context.Context, string) (DrainPlan, error) { return f.plan, nil }

func (f *fakeAPI) StartDrain(_ context.Context, id string) (DrainState, error) {
	if err := f.record("drain " + id); err != nil {
		return DrainState{}, err
	}
	return f.drains[0], nil
}

func (f *fakeAPI) DrainStatus(context.Context, string) (DrainState, error) { return f.drains[1], nil }

func drainFake() *fakeAPI {
	api := newFake()
	api.slow.Nodes[0].ID = "node_1"
	api.plan = DrainPlan{Stays: 1, Items: []DrainItem{{Kind: "database", Name: "main", Reason: "no room elsewhere"}}}
	api.drains = []DrainState{
		{ID: "dr_1", Status: "running"},
		{ID: "dr_1", Status: "failed", Done: true, Blocked: []DrainItem{{Kind: "app", Name: "web", Reason: "pinned"}}},
	}
	return api
}

func TestNodeDrainShowsThePlanAndNeedsTheTypedName(t *testing.T) {
	api := drainFake()
	m, cmd := press(newTestModel(t, api, false), "4", "D")
	next, _ := m.Update(cmd())
	m = next.(Model)
	if m.mode != modeConfirm || !strings.Contains(m.render(), "no room elsewhere") || len(api.calls) != 0 {
		t.Fatalf("mode = %v calls = %v, want the plan and a confirmation", m.mode, api.calls)
	}
	m, cmd = press(typeText(m, "n1"), "enter")
	next, _ = m.Update(cmd())
	m = next.(Model)
	if !slices.Equal(api.calls, []string{"drain node_1"}) || !strings.Contains(m.render(), "running") {
		t.Fatalf("calls = %v, want one drain shown as running", api.calls)
	}
	next, cmd = m.Update(drainPollMsg{seq: m.drain.seq, gen: m.gen})
	next, _ = next.(Model).Update(cmd())
	if got := next.(Model).render(); !strings.Contains(got, "blocked  app web: pinned") {
		t.Errorf("blocked resource not listed:\n%s", got)
	}
}

func TestNodeDrainReadOnly(t *testing.T) {
	m, cmd := press(newTestModel(t, drainFake(), true), "4", "D")
	if cmd != nil || m.screen == screenDrain || !strings.Contains(m.notice, readOnlyNotice) {
		t.Errorf("read-only drain: screen = %v notice = %q", m.screen, m.notice)
	}
}

func TestNodeActionsOnTheOnlyServerExplainWhy(t *testing.T) {
	for _, k := range []string{"D", "x"} {
		api := newFake()
		api.slow.Nodes[0].ID = "local"
		m, cmd := press(newTestModel(t, api, false), "4", k)
		if cmd != nil || m.mode == modeConfirm || !strings.Contains(m.notice, "only server") {
			t.Errorf("%s: mode = %v notice = %q, want an explanation and no action", k, m.mode, m.notice)
		}
	}
}
