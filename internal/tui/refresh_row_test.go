package tui

import (
	"strings"
	"testing"
	"time"
)

func TestRefreshKeepsSelectedAlertAndBackup(t *testing.T) {
	api := newFake()
	m := newTestModel(t, api, false)

	m, _ = press(m, "6", "j")
	want := m.attention[1].Subject
	fast := api.fast
	fast.Attention = append([]AttentionRow{{Severity: "critical", Kind: "node", Subject: "n1", Title: "node down"}}, fast.Attention...)
	m = m.applyFast(fast)
	if r, _ := m.selectedRow(); r.Cells[1].Text != want {
		t.Errorf("alert cursor moved from %q to %q", want, r.Cells[1].Text)
	}

	m, _ = press(m, "7")
	old := api.slow.Backups[0]
	slow := api.slow
	slow.Backups = []BackupRow{{Resource: "main", Kind: "database", Status: "running", StartedAt: old.StartedAt.Add(time.Hour)}, old}
	m = m.applySlow(slow)
	if r, _ := m.selectedRow(); r.ID != backupKey(old) {
		t.Errorf("backup cursor moved to %q", r.ID)
	}
}

func TestStaleApprovalsReplyIsDropped(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m, first := press(m, "a")
	m, second := press(m, "R")
	next, _ := m.Update(second())
	m = next.(Model)
	stale := first().(approvalsMsg)
	stale.rows = []ApprovalRow{{ID: "old", App: "gone"}}
	next, _ = m.Update(stale)
	for _, a := range next.(Model).approvals {
		if a.ID == "old" {
			t.Fatal("older reply replaced the newer list")
		}
	}
}

func TestPausingLogsKeepsNewestLine(t *testing.T) {
	m := newTestModel(t, newFake(), false)
	m.screen = screenLogs
	for range 50 {
		m.logs.lines = append(m.logs.lines, logEntry{text: "line"})
	}
	m.logs.lines = append(m.logs.lines, logEntry{text: "newest"})
	m.logs.follow = true
	m, _ = press(m, "f")
	if got := strings.Join(m.logLines(), "\n"); !strings.Contains(got, "newest") {
		t.Errorf("paused view lost the newest line:\n%s", got)
	}
}
