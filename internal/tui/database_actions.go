package tui

import tea "charm.land/bubbletea/v2"

// databaseKeys are the action keys that act on a database instead of an app.
var databaseKeys = map[string]actionKind{"r": actDBRestart, "o": actDBStart, "x": actDBStop, "b": actDBBackup}

// contextDatabase is the database a bare action key applies to.
func (m Model) contextDatabase() string {
	// ref: 2dfb37aa2fb4
	if m.view != viewDatabases {
		return ""
	}
	name := ""
	switch {
	case m.screen == screenList:
		if r, ok := m.selectedRow(); ok {
			name = r.Key
		}
	case m.screen == screenDetail && m.detailKind == LogDatabase:
		name = m.detailName
	}
	for _, d := range m.databases {
		if d.Name == name {
			return name
		}
	}
	return ""
}

// prepareDatabase opens the typed-name confirmation for a database action.
func (m Model) prepareDatabase(kind actionKind, name string) (tea.Model, tea.Cmd) {
	if m.opts.ReadOnly {
		m.notice, m.noticeErr = readOnlyNotice, true
		return m, nil
	}
	p := pendingAction{kind: kind, app: name, summary: actionVerbs[kind] + " database " + clean(name)}
	m.pending, m.mode, m.input = &p, modeConfirm, ""
	return m, nil
}

func isDatabaseAction(kind actionKind) bool {
	switch kind {
	case actDBRestart, actDBStart, actDBStop, actDBBackup:
		return true
	}
	return false
}
