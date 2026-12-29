package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// key identifies an alert across refreshes. One app can have several failing tasks.
func (a AttentionRow) key() string {
	// ref: 13de8ae92fef
	if a.TaskID == "" {
		return a.Kind + ":" + a.Subject
	}
	return a.Kind + ":" + a.Subject + ":" + a.TaskID
}

// runnableAlert is the selected or open alert whose task the caller may run.
func (m Model) runnableAlert() (AttentionRow, bool) {
	if m.view != viewAlerts {
		return AttentionRow{}, false
	}
	key := ""
	switch m.screen {
	case screenList:
		r, ok := m.selectedRow()
		if !ok {
			return AttentionRow{}, false
		}
		_, key, _ = strings.Cut(r.Key, ":")
	case screenDetail:
		key = m.detailName
	}
	a, ok := m.findAlert(key)
	if !ok || a.TaskID == "" || !a.CanRun {
		return AttentionRow{}, false
	}
	return a, true
}

// prepareJobRun opens the typed-name confirmation to run a failing task.
func (m Model) prepareJobRun() (tea.Model, tea.Cmd) {
	a, ok := m.runnableAlert()
	if !ok {
		return m, nil
	}
	if m.opts.ReadOnly {
		m.notice, m.noticeErr = readOnlyNotice, true
		return m, nil
	}
	p := pendingAction{kind: actRunJob, app: a.Subject, jobID: a.TaskID, jobName: a.TaskName,
		summary: "run task " + clean(a.TaskName) + " on " + clean(a.Subject)}
	m.pending, m.mode, m.input = &p, modeConfirm, ""
	return m, nil
}
