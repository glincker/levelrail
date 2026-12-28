package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func (f *fakeAPI) RestartDatabase(_ context.Context, n string) error {
	return f.record("db restart " + n)
}
func (f *fakeAPI) StartDatabase(_ context.Context, n string) error { return f.record("db start " + n) }
func (f *fakeAPI) StopDatabase(_ context.Context, n string) error  { return f.record("db stop " + n) }
func (f *fakeAPI) BackupDatabase(_ context.Context, n string) error {
	return f.record("db backup " + n)
}

func TestDatabaseActionsNeedTheTypedName(t *testing.T) {
	for k, want := range map[string]string{"r": "db restart main", "o": "db start main", "x": "db stop main", "b": "db backup main"} {
		api := newFake()
		m := newTestModel(t, api, false)
		m, _ = press(m, "2")
		m, _ = press(m, k)
		if m.mode != modeConfirm {
			t.Fatalf("%s: mode = %v, want the confirmation", k, m.mode)
		}
		m = typeText(m, "main")
		_, cmd := press(m, "enter")
		if cmd == nil {
			t.Fatalf("%s: confirmed action ran nothing", k)
		}
		cmd()
		if !slices.Contains(api.calls, want) {
			t.Errorf("%s: calls = %v, want %q", k, api.calls, want)
		}
	}
}

func TestDatabaseActionsReadOnly(t *testing.T) {
	m := newTestModel(t, newFake(), true)
	m, _ = press(m, "2")
	m, _ = press(m, "x")
	if m.mode == modeConfirm || !strings.Contains(m.notice, readOnlyNotice) {
		t.Errorf("read-only stop: mode = %v notice = %q", m.mode, m.notice)
	}
}
