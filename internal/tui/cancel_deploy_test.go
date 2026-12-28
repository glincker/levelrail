package tui

import (
	"context"
	"slices"
	"strings"
	"testing"
)

func (f *fakeAPI) CancelDeploy(_ context.Context, app, id string) error {
	return f.record("cancel " + app + " " + id)
}

func queuedDeployModel(t *testing.T, api *fakeAPI, readOnly bool) Model {
	t.Helper()
	api.fast.Deploys = []DeployRow{{ID: "d-queued", App: "web", Status: "queued", StartedAt: fixedNow}}
	m, _ := press(newTestModel(t, api, readOnly), "3")
	return m
}

func TestCancelDeployConfirmsAndCancelsOnce(t *testing.T) {
	api := newFake()
	m := queuedDeployModel(t, api, false)
	m, _ = press(m, "X")
	if m.mode != modeConfirm {
		t.Fatalf("mode = %v notice = %q, want the confirmation", m.mode, m.notice)
	}
	m = typeText(m, "web")
	m, cmd := press(m, "enter")
	if cmd == nil {
		t.Fatal("confirmed cancel ran nothing")
	}
	cmd()
	if _, again := press(m, "enter"); again != nil {
		again()
	}
	if want := []string{"cancel web d-queued"}; !slices.Equal(api.calls, want) {
		t.Errorf("calls = %v, want %v", api.calls, want)
	}
}

func TestCancelDeployRefused(t *testing.T) {
	m := queuedDeployModel(t, newFake(), true)
	m, _ = press(m, "X")
	if m.mode == modeConfirm || !strings.Contains(m.notice, readOnlyNotice) {
		t.Errorf("read-only: mode = %v notice = %q", m.mode, m.notice)
	}
	m, _ = press(newTestModel(t, newFake(), false), "3", "X")
	if m.mode == modeConfirm || !m.noticeErr {
		t.Errorf("finished deploy: mode = %v notice = %q", m.mode, m.notice)
	}
}
