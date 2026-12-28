package tui

import (
	"fmt"
	"strconv"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

const detailRecentRows = 8

func (m Model) detailLines() []string {
	if m.screen == screenDeploy {
		return m.deployDetail()
	}
	if m.screen == screenDrain {
		return m.drainLines()
	}
	if m.infoDetail() {
		switch m.view {
		case viewNodes:
			return m.nodeDetail()
		case viewDomains:
			return m.domainDetail()
		case viewAlerts:
			return m.alertDetail()
		}
		return m.backupDetail()
	}
	if m.detailKind == LogDatabase {
		return m.databaseDetail()
	}
	return m.appDetail()
}

func kv(m Model, k, v string) string {
	return m.st.muted.Render(pad(k, 10)) + clean(v)
}

func (m Model) appDetail() []string {
	a, ok := m.findApp(m.detailName)
	if !ok {
		return []string{fmt.Sprintf("App %q was not found (deleted, or not visible to this profile). Press esc to go back.", clean(m.detailName))}
	}
	out := []string{
		m.st.bold.Render(clean(a.Name)) + "  " + m.st.tone[a.Tone].Render(clean(a.Status)),
		kv(m, "image", orDash(a.Image)),
		kv(m, "replicas", replicas(a.Replicas)+"   strategy: "+orDash(a.Strategy)+"   node: "+orDash(a.Node)),
		kv(m, "domains", strings.Join(nonEmpty(a.Domains), ", ")),
		"",
		m.st.bold.Render("Recent deploys"),
	}
	cols, rows := m.deployTable(a.Name)
	return append(out, m.subTable(cols, rows, "No deploys recorded for this app yet.")...)
}

func (m Model) databaseDetail() []string {
	var d DBRow
	found := false
	for _, x := range m.databases {
		if x.Name == m.detailName {
			d, found = x, true
		}
	}
	if !found {
		return []string{fmt.Sprintf("Database %q was not found. Press esc to go back.", clean(m.detailName))}
	}
	state := "active"
	if d.Stopped {
		state = "suspended"
	}
	access := "private"
	if d.Public {
		access = "publicly reachable"
	}
	out := []string{
		m.st.bold.Render(clean(d.Name)) + "  " + clean(d.Engine) + " " + clean(d.Version),
		kv(m, "state", state+"   access: "+access+"   node: "+orDash(d.Node)),
		kv(m, "backups", orDash(d.Schedule)),
		"",
		m.st.bold.Render("Recent backups"),
	}
	cols, rows := m.backupTable(d.Name)
	return append(out, m.subTable(cols, rows, "No backups recorded for this database yet.")...)
}

// infoDetail reports a read-only detail of a node, domain, alert or backup, which has no logs.
func (m Model) infoDetail() bool {
	return m.screen == screenDetail && (m.view == viewNodes || m.view == viewDomains || m.view == viewAlerts || m.view == viewBackups)
}

func (m Model) command(args string) []string {
	return []string{"", m.st.bold.Render("From the shell"), "  " + orDash(m.opts.Prog) + " " + clean(args)}
}

func (m Model) nodeDetail() []string {
	for _, n := range m.nodes {
		if n.Name != m.detailName {
			continue
		}
		sched := "open"
		if !n.Schedulable {
			sched = "cordoned"
		}
		local := "no"
		if n.Local {
			local = "yes"
		}
		out := []string{
			m.st.bold.Render(clean(n.Name)) + "  " + clean(n.Status),
			kv(m, "address", orDash(n.Address)),
			kv(m, "schedule", sched),
			kv(m, "seen", age(m.opts.Now(), n.LastSeen)),
			kv(m, "local", local),
		}
		if n.unrecorded() {
			return append(out, m.command("nodes capacity "+n.ID)...)
		}
		return append(out, m.command("nodes get "+n.Name)...)
	}
	return []string{fmt.Sprintf("Node %q was not found. Press esc to go back.", clean(m.detailName))}
}

func (m Model) domainDetail() []string {
	for _, d := range m.domains {
		if d.Domain != m.detailName {
			continue
		}
		out := []string{
			m.st.bold.Render(clean(d.Domain)),
			kv(m, "app", orDash(d.App)),
			kv(m, "tls", orDash(d.TLS)),
			kv(m, "kind", orDash(d.Kind)),
		}
		return append(out, m.command("domains diagnose "+d.Domain)...)
	}
	return []string{fmt.Sprintf("Domain %q was not found. Press esc to go back.", clean(m.detailName))}
}

func (m Model) findAlert(key string) (AttentionRow, bool) {
	for _, a := range m.attention {
		if a.key() == key {
			return a, true
		}
	}
	return AttentionRow{}, false
}

// alertApp is the app of the open alert, "" when the alert is not about an app.
func (m Model) alertApp() string {
	if m.screen != screenDetail || m.view != viewAlerts {
		return ""
	}
	a, ok := m.findAlert(m.detailName)
	if !ok {
		return ""
	}
	if _, ok := m.findApp(a.Subject); !ok {
		return ""
	}
	return a.Subject
}

func (m Model) openAlertApp(app string) (tea.Model, tea.Cmd) {
	m = m.switchView(viewApps)
	for i, r := range m.rows() {
		if r.Key == app {
			m.cursor = i
			m.fixScroll()
			return m.drill()
		}
	}
	return m, nil
}

func (m Model) wrapped(s string) []string {
	return strings.Split(ansi.Wrap(clean(s), m.w, ""), "\n")
}

func (m Model) alertDetail() []string {
	a, ok := m.findAlert(m.detailName)
	if !ok {
		return []string{"This alert is no longer open. Press esc to go back."}
	}
	out := []string{m.st.tone[severityTone(a.Severity)].Render(clean(a.Severity)) + "  " + clean(a.Subject)}
	for _, l := range m.wrapped(a.Title) {
		out = append(out, m.st.bold.Render(l))
	}
	if a.Detail != "" {
		out = append(append(out, ""), m.wrapped(a.Detail)...)
	}
	if a.Action != "" {
		out = append(append(out, "", m.st.bold.Render("What to do")), m.wrapped(a.Action)...)
	}
	if a.Command != "" {
		return append(out, "", m.st.bold.Render("From the shell"), "  "+clean(a.Command))
	}
	return append(out, m.command("attention")...)
}

// backupKey identifies a backup across refreshes, where its row index is not stable.
func backupKey(b BackupRow) string {
	return b.Resource + "|" + strconv.FormatInt(b.StartedAt.UnixNano(), 10)
}

func (m Model) backupKeyAt(rowKey string) (string, bool) {
	head, _, _ := strings.Cut(rowKey, ":")
	i, err := strconv.Atoi(head)
	if err != nil || i < 0 || i >= len(m.backups) {
		return "", false
	}
	return backupKey(m.backups[i]), true
}

func (m Model) backupDetail() []string {
	for _, b := range m.backups {
		if backupKey(b) != m.detailName {
			continue
		}
		out := []string{
			m.st.bold.Render(clean(b.Resource)) + "  " + clean(b.Status),
			kv(m, "kind", orDash(b.Kind)),
			kv(m, "size", humanBytes(b.SizeBytes)),
			kv(m, "age", age(m.opts.Now(), b.StartedAt)),
		}
		cmd := "backups list-all"
		if b.Kind == "database" {
			cmd = "backups list " + b.Resource
		}
		return append(out, m.command(cmd)...)
	}
	return []string{"This backup is no longer listed. Press esc to go back."}
}

func (m Model) subTable(cols []string, rows []Row, empty string) []string {
	if len(rows) == 0 {
		return []string{empty}
	}
	if len(rows) > detailRecentRows {
		rows = rows[:detailRecentRows]
	}
	return renderTable(m.st, cols, rows, m.w, detailRecentRows, -1, 0)
}

func nonEmpty(in []string) []string {
	if len(in) == 0 {
		return []string{"-"}
	}
	return in
}
