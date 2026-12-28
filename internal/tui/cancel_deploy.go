package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
)

// contextDeploy is the deploy a cancel applies to.
func (m Model) contextDeploy() (DeployRow, bool) {
	// ref: d6d718756c53
	switch {
	case m.screen == screenDeploy:
		return m.findDeploy(m.diag.id)
	case m.screen == screenList && m.view == viewDeploys:
		return m.findDeploy(m.selectedKey())
	}
	return DeployRow{}, false
}

// cancellable mirrors the statuses the cancel endpoint accepts.
func cancellable(status string) bool {
	switch strings.ToLower(status) {
	case "queued", "held", "running":
		return true
	}
	return false
}

// prepareCancelDeploy opens the typed-name confirmation for a cancel.
func (m Model) prepareCancelDeploy() (tea.Model, tea.Cmd) {
	if m.opts.ReadOnly {
		m.notice, m.noticeErr = readOnlyNotice, true
		return m, nil
	}
	d, ok := m.contextDeploy()
	if !ok || !cancellable(d.Status) {
		m.notice, m.noticeErr = "select a queued, held or running deploy to cancel", true
		return m, nil
	}
	p := pendingAction{kind: actCancelDeploy, app: d.App, deployID: d.ID,
		summary: "cancel " + clean(d.Status) + " deploy " + shortID(d.ID, 8) + " of " + clean(d.App)}
	m.pending, m.mode, m.input = &p, modeConfirm, ""
	return m, nil
}
