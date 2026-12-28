package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type diagState struct {
	id      string
	seq     int
	loading bool
	err     string
	data    Diagnosis
}

type diagMsg struct {
	seq, gen int
	data     Diagnosis
	err      error
}

// openDeploy shows one deploy, fetching the diagnosis only when it failed.
func (m Model) openDeploy(id string) (tea.Model, tea.Cmd) {
	// ref: 67ac42163896
	d, ok := m.findDeploy(id)
	if !ok {
		return m, nil
	}
	m.detailKind, m.detailName = LogApp, d.App
	m.screen = screenDeploy
	m.diag = diagState{id: id, seq: m.diag.seq + 1}
	if deployTone(d.Status) != ToneDanger {
		return m, nil
	}
	m.diag.loading = true
	api, ctx, gen, seq := m.api, m.ctx, m.gen, m.diag.seq
	return m, func() tea.Msg {
		c, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		data, err := api.Diagnose(c, d.App, id)
		return diagMsg{seq: seq, gen: gen, data: data, err: err}
	}
}

func (m Model) handleDiagnosis(msg diagMsg) Model {
	if msg.gen != m.gen || msg.seq != m.diag.seq {
		return m
	}
	m.diag.loading = false
	if msg.err != nil {
		m.diag.err = clean(msg.err.Error())
		return m
	}
	m.diag.data = msg.data
	return m
}

func (m Model) findDeploy(id string) (DeployRow, bool) {
	for _, d := range m.deploys {
		if d.ID == id {
			return d, true
		}
	}
	return DeployRow{}, false
}

// wrapText cleans server text line by line and wraps it to the window.
func (m Model) wrapText(s string) []string {
	var out []string
	for _, line := range strings.Split(s, "\n") {
		out = append(out, strings.Split(ansi.Wrap(clean(line), m.w, ""), "\n")...)
	}
	return out
}

func (m Model) deployDetail() []string {
	d, ok := m.findDeploy(m.diag.id)
	if !ok {
		return []string{fmt.Sprintf("Deploy %q is no longer listed. Press esc to go back.", clean(m.diag.id))}
	}
	out := []string{
		m.st.bold.Render(clean(d.App)) + "  " + m.st.tone[deployTone(d.Status)].Render(clean(d.Status)),
		kv(m, "deploy", d.ID),
		kv(m, "trigger", orDash(d.Trigger)+"   env: "+orDash(d.Env)),
		kv(m, "commit", orDash(shortID(d.Commit, 8))+"   branch: "+orDash(d.Branch)),
		kv(m, "started", age(m.opts.Now(), d.StartedAt)+" ago"),
		"",
	}
	switch {
	case deployTone(d.Status) != ToneDanger:
		return out
	case m.diag.loading:
		return append(out, "Diagnosing the failure...")
	case m.diag.err != "":
		return append(append(out, m.wrapText(m.diag.err)...), m.diagnoseCommand(d))
	}
	x := m.diag.data
	out = append(out, m.st.bold.Render("What happened"))
	out = append(out, m.wrapText(orDash(x.Explanation))...)
	if x.Suggestion != "" {
		out = append(out, "", m.st.bold.Render("Suggestion"))
		out = append(out, m.wrapText(x.Suggestion)...)
	}
	if x.Confidence != "" {
		out = append(out, m.st.muted.Render("confidence: "+clean(x.Confidence)))
	}
	out = append(out, "", m.st.bold.Render("Fix from the shell"))
	for _, f := range x.Fixes {
		out = append(out, m.wrapText(fmt.Sprintf("%d. %s", f.N, f.Label))...)
		if f.Hint != "" {
			out = append(out, m.wrapText("   "+f.Hint)...)
		}
		if cmd := m.fixCommand(d, f); cmd != "" {
			out = append(out, "   "+cmd)
		}
	}
	return append(out, m.diagnoseCommand(d))
}

func (m Model) diagnoseCommand(d DeployRow) string {
	prog := m.opts.Prog
	if prog == "" {
		prog = "levelrail"
	}
	return fmt.Sprintf("%s apps diagnose %s --deploy %s", prog, clean(d.App), clean(d.ID))
}

// fixCommand is empty for manual fixes, which the CLI cannot apply.
func (m Model) fixCommand(d DeployRow, f FixRow) string {
	if f.Kind != "patch" && f.Kind != "input" {
		return ""
	}
	cmd := fmt.Sprintf("%s --apply-fix %d", m.diagnoseCommand(d), f.N)
	for _, field := range f.Inputs {
		cmd += " --input " + clean(field) + "=VALUE"
	}
	if f.Redeploy {
		cmd += " --redeploy"
	}
	return cmd
}
