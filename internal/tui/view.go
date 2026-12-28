package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

const (
	minWidth  = 40
	minHeight = 8
)

// View draws the UI in the alternate screen, which bubbletea v2 sets per view instead of per program.
func (m Model) View() tea.View {
	v := tea.NewView(m.render())
	v.AltScreen = true
	return v
}

// render draws header, tabs, body and footer to exactly m.h lines.
func (m Model) render() string {
	if m.w <= 0 || m.h <= 0 {
		return ""
	}
	if m.w < minWidth || m.h < minHeight {
		return truncate(fmt.Sprintf("terminal too small (need %dx%d)", minWidth, minHeight), m.w)
	}
	body := m.bodyLines()
	bodyH := m.h - 4
	if len(body) > bodyH {
		body = body[:bodyH]
	}
	for len(body) < bodyH {
		body = append(body, "")
	}
	lines := append([]string{m.headerLine(), m.tabsLine()}, body...)
	lines = append(lines, m.promptLine(), m.hintLine())
	for i, l := range lines {
		lines[i] = truncate(l, m.w)
	}
	return strings.Join(lines, "\n")
}

func (m Model) headerLine() string {
	parts := []hint{{m.st.bold.Render(orDash(m.opts.Prog)), keepHint}}
	if m.opts.ReadOnly {
		parts = append(parts, hint{m.st.banner.Render("[READ-ONLY]"), keepHint})
	}
	parts = append(parts, hint{"ctx:" + m.ctxLabel(), keepHint})
	if m.opts.Host != "" {
		parts = append(parts, hint{clean(m.opts.Host), 40})
	}
	ver := "server:?"
	if m.server.Version != "" {
		ver = "server:" + clean(m.server.Version)
		if m.server.UpdateAvailable {
			ver += " (update available)"
		}
	}
	parts = append(parts, hint{ver, 30}, hint{m.meshText(), 20})
	crit, total := m.incidentCounts()
	inc := fmt.Sprintf("incidents:%d attention:%d", crit, total)
	if crit > 0 {
		inc = m.st.tone[ToneDanger].Render(inc)
	}
	parts = append(parts, hint{inc, keepHint}, hint{"every " + m.opts.Refresh.String(), 10})
	return fitHints(parts, m.w)
}

func (m Model) meshText() string {
	if m.panelState(SecMesh) == panelLoading {
		return "mesh:?"
	}
	if !m.mesh.Enabled {
		return "mesh:off"
	}
	return fmt.Sprintf("mesh:%d/%d", m.mesh.Healthy, m.mesh.Peers)
}

func (m Model) incidentCounts() (critical, total int) {
	for _, a := range m.attention {
		total++
		if strings.EqualFold(a.Severity, "critical") {
			critical++
		}
	}
	return critical, total
}

const tabMinName = 3

func (m Model) tabsLine() string {
	names := m.tabNames()
	parts := make([]string, 0, viewCount)
	for v := viewID(0); v < viewCount; v++ {
		label := fmt.Sprintf("%d %s%s", v+1, names[v], m.count(v))
		if names[v] == "" {
			label = fmt.Sprintf("%d%s", v+1, m.count(v))
		}
		if v == m.view && m.screen == screenList {
			label = m.st.tabOn.Render(label)
		} else {
			label = m.st.muted.Render(label)
		}
		parts = append(parts, label)
	}
	return strings.Join(parts, "  ")
}

// tabNames shortens inactive names, widest first, so every tab number stays on screen.
func (m Model) tabNames() [viewCount]string {
	names := viewNames
	total := 2 * (int(viewCount) - 1)
	for v := viewID(0); v < viewCount; v++ {
		total += width(fmt.Sprintf("%d %s%s", v+1, names[v], m.count(v)))
	}
	for total > m.w {
		var widest *string
		for i := range names {
			if viewID(i) != m.view && len(names[i]) > tabMinName && (widest == nil || len(names[i]) > len(*widest)) {
				widest = &names[i]
			}
		}
		if widest == nil {
			break
		}
		*widest = (*widest)[:len(*widest)-1]
		total--
	}
	if total > m.w {
		for v := range names {
			if viewID(v) != m.view {
				names[v] = ""
			}
		}
	}
	return names
}

func (m Model) count(v viewID) string {
	n := 0
	switch v {
	case viewApps:
		n = len(m.apps)
	case viewDatabases:
		n = len(m.databases)
	case viewDeploys:
		n = len(m.deploys)
	case viewNodes:
		n = len(m.nodes)
	case viewDomains:
		n = len(m.domains)
	case viewAlerts:
		n = len(m.attention)
	case viewBackups:
		n = len(m.backups)
	}
	return fmt.Sprintf("(%d)", n)
}

func (m Model) promptLine() string {
	switch m.mode {
	case modeFilter:
		if m.screen == screenLogs {
			return "/" + m.logs.filter + "_"
		}
		return "/" + m.filter + "_"
	case modeCommand:
		return ":" + m.input + "_"
	case modeReason:
		if p := m.pending; p != nil {
			return fmt.Sprintf("reject %s: reason (enter rejects, esc cancels) > %s_", clean(p.app), m.input)
		}
	case modeConfirm:
		if p := m.pending; p != nil {
			return fmt.Sprintf("%s: type %q to confirm (enter runs, esc cancels) > %s_", p.summary, p.app, m.input)
		}
	}
	if m.notice != "" {
		if m.noticeErr {
			return m.st.tone[ToneDanger].Render(m.notice)
		}
		return m.st.tone[ToneSuccess].Render(m.notice)
	}
	if m.screen == screenLogs {
		if m.logs.filter != "" {
			return fmt.Sprintf("filter: %s (esc clears)", m.logs.filter)
		}
		return ""
	}
	if m.filter != "" {
		return fmt.Sprintf("filter: %s (%d shown, esc clears)", m.filter, len(m.rows()))
	}
	return ""
}

func (m Model) hintLine() string {
	var h string
	switch {
	case m.mode == modeHelp:
		h = "any key closes help"
	case m.mode == modeApprovals:
		h = "j/k move  y approve  n reject  R refresh  esc back"
	case m.mode == modeSwitch:
		h = "j/k move  enter switch  esc cancel"
	case m.screen == screenLogs:
		h = "j/k scroll  g/G top/bottom  / filter  f follow  c clear  esc back  ? help"
	case m.screen == screenDrain:
		h = "esc back  ? help"
		if m.canStartDrain() {
			h = "enter drain  " + h
		}
	case m.infoDetail():
		h = "esc back  ? help"
		if m.contextNode() != "" && !m.opts.ReadOnly {
			h = "x cordon  o uncordon  D drain  " + h
		}
		if _, ok := m.runnableAlert(); ok && !m.opts.ReadOnly {
			h = "t run task  " + h
		}
		if m.alertApp() != "" {
			h = "enter open app  " + h
		}
	case m.screen == screenDetail && m.detailKind == LogDatabase:
		hints := append([]hint{{"l logs", 60}}, m.mutationHints()...)
		h = fitHints(append(hints, hint{"esc back", 90}, hint{"? help", keepHint}), m.w)
	case m.screen == screenDetail, m.screen == screenDeploy:
		hints := append([]hint{{"l logs", 60}}, m.mutationHints()...)
		h = fitHints(append(hints, hint{"esc back", 90}, hint{"? help", keepHint}), m.w)
	default:
		hints := []hint{{"j/k move", 45}, {"enter open", 50}, {"/ filter", 40}, {": cmd", 35}, {"c ctx", 15}, {"R refresh", 20}, {"l logs", 60}}
		hints = append(hints, m.mutationHints()...)
		if _, ok := m.runnableAlert(); ok && !m.opts.ReadOnly {
			hints = append(hints, hint{"t run task", 70})
		}
		h = fitHints(append(hints, hint{"? help", keepHint}, hint{"q quit", keepHint}), m.w)
	}
	return m.st.muted.Render(h)
}

// hint is one footer entry; the lowest priority goes first when the line is too wide.
type hint struct {
	text string
	prio int
}

const keepHint = 100

func fitHints(hints []hint, w int) string {
	for {
		parts := make([]string, len(hints))
		low := -1
		for i, h := range hints {
			parts[i] = h.text
			if h.prio < keepHint && (low < 0 || h.prio < hints[low].prio) {
				low = i
			}
		}
		line := strings.Join(parts, "  ")
		if low < 0 || width(line) <= w {
			return line
		}
		hints = append(hints[:low], hints[low+1:]...)
	}
}

// mutationHints names the action keys, only when an app is in context to act on.
func (m Model) mutationHints() []hint {
	if m.opts.ReadOnly {
		return nil
	}
	if m.contextNode() != "" {
		return []hint{{"x cordon", 80}, {"o uncordon", 79}, {"D drain", 78}}
	}
	if m.contextDatabase() != "" {
		return []hint{{"r restart", 80}, {"b back up", 79}, {"x stop", 78}, {"o start", 77}}
	}
	if _, ok := m.findApp(m.contextApp()); !ok {
		return nil
	}
	hints := []hint{{"r restart", 80}, {"d deploy", 79}, {"b rollback", 78}, {"x stop", 77}, {"o start", 76}, {"s scale", 75}, {"e env", 74}}
	if d, ok := m.contextDeploy(); ok && cancellable(d.Status) {
		hints = append(hints, hint{"X cancel deploy", 81})
	}
	return hints
}

func (m Model) bodyLines() []string {
	switch {
	case m.mode == modeHelp:
		return m.helpLines()
	case m.mode == modeSwitch:
		return m.switchLines()
	case m.mode == modeApprovals:
		return m.approvalLines()
	case m.screen == screenLogs:
		return m.logLines()
	case m.screen == screenDetail, m.screen == screenDeploy, m.screen == screenDrain:
		return m.detailLines()
	}
	return m.listLines()
}

func (m Model) listLines() []string {
	name := strings.ToLower(viewNames[m.view])
	sec := m.sectionOf(m.view)
	if m.panelState(sec) == panelLoading {
		return []string{m.loadingText(name)}
	}
	if !m.panels[sec].loaded {
		return m.offlinePanel(viewNames[m.view], sec)
	}
	var lines []string
	rows := m.rows()
	switch {
	case len(rows) == 0 && m.filter != "":
		lines = []string{fmt.Sprintf("No %s match %q. Press esc to clear the filter.", name, m.filter)}
	case len(rows) == 0:
		lines = []string{m.emptyCopy()}
	default:
		lines = renderTable(m.st, m.columns(m.view), rows, m.w, m.listHeight(), m.cursor, m.offset)
	}
	if marker := m.panelMarker(sec); marker != "" {
		lines = append([]string{marker}, lines...)
	}
	return lines
}

func (m Model) sectionOf(v viewID) string {
	return [viewCount]string{SecApps, SecDatabases, SecDeploys, SecNodes, SecDomains, SecAttention, SecBackups}[v]
}

func (m Model) emptyCopy() string {
	p := m.opts.Prog
	switch m.view {
	case viewApps:
		return "No apps yet. Deploy one with `" + p + " up` or from the dashboard."
	case viewDatabases:
		return "No databases yet. Create one with `" + p + " databases create`."
	case viewDeploys:
		return "No deployments yet. Press 1, pick an app and press d to deploy."
	case viewNodes:
		return "No nodes registered. Enroll one with `" + p + " nodes join-token`."
	case viewDomains:
		return "No domains yet. Add one with `" + p + " domains` or from the dashboard."
	case viewAlerts:
		return "Nothing needs attention."
	default:
		return "No backups recorded yet. Configure a backup target and schedule in the dashboard."
	}
}

func (m Model) logLines() []string {
	l := m.logs
	title := fmt.Sprintf("logs: %s", clean(l.name))
	mode := "following"
	if !l.follow {
		mode = "paused"
	}
	shown := filterLog(l.lines, l.filter)
	count := fmt.Sprintf("%d lines", len(l.lines))
	if l.filter != "" {
		count = fmt.Sprintf("%d of %d lines match", len(shown), len(l.lines))
	}
	out := []string{m.st.bold.Render(title) + m.st.muted.Render(fmt.Sprintf("  [%s, %s]", mode, count))}
	if l.ended != "" {
		out[0] += "  " + m.st.tone[ToneWarning].Render(l.ended+", press l from the list to reopen")
	}
	h := m.logHeight()
	top := l.top
	maxTop := len(shown) - h
	if maxTop < 0 {
		maxTop = 0
	}
	if l.follow || top > maxTop {
		top = maxTop
	}
	if len(l.lines) == 0 && l.ended == "" {
		return append(out, "Waiting for log output...")
	}
	if len(shown) == 0 && len(l.lines) > 0 {
		return append(out, "No lines match this filter.")
	}
	for i := top; i < len(shown) && i < top+h; i++ {
		e := shown[i]
		out = append(out, m.st.tone[e.tone].Render(truncate(e.text, m.w)))
	}
	return out
}

func (m Model) helpLines() []string {
	lines := []string{
		m.st.bold.Render("Keys"),
		"  j/k, up/down      move          g/G   top/bottom      ctrl-d/ctrl-u  half page",
		"  1-7, tab          switch view   enter drill into row    esc/q          back",
		"  /                 filter rows   :     command bar       l              logs",
		"  c or :ctx         switch saved context (! = protected)   R  refresh panel (r too when stale/offline)",
		"  f (in logs)       follow        c     clear logs      ctrl-c         quit",
	}
	if m.opts.ReadOnly {
		lines = append(lines, "", "Read-only mode: restart, deploy, rollback, stop, start, scale, env, cancel, cordon, drain and task runs are disabled.")
	} else {
		lines = append(lines,
			"  r restart   d deploy   b rollback   x stop   o start   s scale   e env   (each asks you to type the app name)",
			"  a or :approvals   waiting deploys (y/n)   in Databases: r restart, x stop, o start, b back up",
			"  X cancel a queued or running deploy   in Nodes: x cordon, o uncordon, D drain",
			"  in Alerts: t run a failing scheduled task again",
			"",
			m.st.bold.Render("Commands"),
			"  :deploy [app]  :restart [app]  :rollback [app]  :stop [app]  :start [app]  :scale [app] N  :env [app] KEY=VALUE",
			"  :<name> fuzzy jump to an app, node or domain and list its CLI verbs",
			"  :logs [name]   :apps :databases :deploys :nodes :domains :alerts :backups   :q",
		)
	}
	lines = append(lines, "", "Secrets and env values are never shown here; use the dashboard to reveal them.")
	return lines
}
