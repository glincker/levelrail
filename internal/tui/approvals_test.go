package tui

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func (f *fakeAPI) Approvals(context.Context) ([]ApprovalRow, error) {
	return []ApprovalRow{{ID: "ap1", App: "web", Action: "deploy", Image: "reg/web:2.1"}}, nil
}
func (f *fakeAPI) Approve(_ context.Context, id string) error { return f.record("approve " + id) }
func (f *fakeAPI) Reject(_ context.Context, id, reason string) error {
	return f.record("reject " + id + " " + reason)
}

func openTestApprovals(t *testing.T, api *fakeAPI, readOnly bool) Model {
	t.Helper()
	m := newTestModel(t, api, readOnly)
	m, cmd := press(m, "a")
	if cmd == nil {
		t.Fatal("a did not fetch approvals")
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

func deliver(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		t.Fatal("decision ran nothing")
	}
	next, _ := m.Update(cmd())
	return next.(Model)
}

func TestApproveNeedsTheAppName(t *testing.T) {
	api := newFake()
	m := openTestApprovals(t, api, false)
	if !strings.Contains(strings.Join(m.approvalLines(), "\n"), "reg/web:2.1") {
		t.Fatalf("list = %v", m.approvalLines())
	}
	m, _ = press(m, "y")
	m, cmd := press(typeText(m, "web"), "enter")
	deliver(t, m, cmd)
	if !slices.Contains(api.calls, "approve ap1") {
		t.Errorf("calls = %v", api.calls)
	}
}

func TestRejectNeedsAReason(t *testing.T) {
	api := newFake()
	m := openTestApprovals(t, api, false)
	m, _ = press(m, "n")
	m, cmd := press(m, "enter")
	if cmd != nil || m.mode != modeReason {
		t.Fatalf("empty reason: mode = %v", m.mode)
	}
	m, cmd = press(typeText(m, "too late"), "enter")
	deliver(t, m, cmd)
	if !slices.Contains(api.calls, "reject ap1 too late") {
		t.Errorf("calls = %v", api.calls)
	}
}

func TestApprovalRefusalIsShown(t *testing.T) {
	api := newFake()
	api.actErr = errors.New("approve needs a step-up confirmation, decide it at http://localhost:9100/approvals")
	m := openTestApprovals(t, api, false)
	m, _ = press(m, "y")
	m, cmd := press(typeText(m, "web"), "enter")
	m = deliver(t, m, cmd)
	if !m.noticeErr || !strings.Contains(m.notice, "/approvals") {
		t.Errorf("notice = %q", m.notice)
	}
}

func TestApprovalsReadOnly(t *testing.T) {
	m := openTestApprovals(t, newFake(), true)
	m, _ = press(m, "y")
	if m.mode != modeApprovals || m.notice != readOnlyNotice {
		t.Errorf("mode = %v notice = %q", m.mode, m.notice)
	}
}
