package tui

import (
	"context"
	"strings"
	"testing"
)

func (f *fakeAPI) RunJob(_ context.Context, app, id string) error {
	return f.record("job run " + app + " " + id)
}

func alertsModel(t *testing.T, api *fakeAPI, readOnly, canRun bool) Model {
	t.Helper()
	api.fast.Attention = []AttentionRow{
		{Severity: "warning", Kind: "scheduled_task_failing", Subject: "web", Title: "Task failing", TaskID: "t1", TaskName: "first", CanRun: canRun},
		{Severity: "warning", Kind: "scheduled_task_failing", Subject: "web", Title: "Task failing", TaskID: "t2", TaskName: "second", CanRun: canRun},
	}
	m := newTestModel(t, api, readOnly)
	m, _ = press(m, "6", "j")
	return m
}

func TestRunFailingTaskNeedsTheTypedName(t *testing.T) {
	for name, open := range map[string]bool{"from the list": false, "from the open alert": true} {
		api := newFake()
		m := alertsModel(t, api, false, true)
		if open {
			next, _ := m.drill()
			m = next.(Model)
		}
		m, _ = press(m, "t")
		if m.mode != modeConfirm || !strings.Contains(m.pending.summary, "run task second on web") {
			t.Fatalf("%s: mode = %v pending = %+v", name, m.mode, m.pending)
		}
		m = typeText(m, "web")
		m, cmd := press(m, "enter")
		if cmd == nil {
			t.Fatalf("%s: no command", name)
		}
		next, _ := m.Update(cmd())
		if got := next.(Model).notice; got != "run of task second on web requested" {
			t.Errorf("%s: notice = %q", name, got)
		}
		if len(api.calls) != 1 || api.calls[0] != "job run web t2" {
			t.Errorf("%s: calls = %v", name, api.calls)
		}
	}
}

func TestRunFailingTaskRefused(t *testing.T) {
	m := alertsModel(t, newFake(), true, true)
	m, _ = press(m, "t")
	if m.mode == modeConfirm || !strings.Contains(m.notice, readOnlyNotice) {
		t.Errorf("read-only: mode = %v notice = %q", m.mode, m.notice)
	}
	m = alertsModel(t, newFake(), false, false)
	m, _ = press(m, "t")
	if m.mode == modeConfirm || strings.Contains(m.View().Content, "t run task") {
		t.Errorf("without can_run: mode = %v", m.mode)
	}
}
