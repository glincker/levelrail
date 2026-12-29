package tui

import (
	"context"
	"fmt"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/glincker/levelrail/internal/apiclient"
)

// nodeKeys are the action keys that act on a node.
var nodeKeys = map[string]actionKind{"x": actCordon, "o": actUncordon, "D": actDrain}

// contextNode is the node a bare action key applies to.
func (m Model) contextNode() string {
	// ref: ec143566ae62
	if m.view != viewNodes {
		return ""
	}
	name := ""
	switch m.screen {
	case screenList:
		name = m.selectedKey()
	case screenDetail:
		name = m.detailName
	}
	if _, ok := m.findNode(name); !ok {
		return ""
	}
	return name
}

func (m Model) findNode(name string) (NodeRow, bool) {
	for _, n := range m.nodes {
		if n.Name == name {
			return n, true
		}
	}
	return NodeRow{}, false
}

// unrecorded is the control plane server with no node record, which the node routes cannot act on.
func (n NodeRow) unrecorded() bool { return n.Local && n.ID == apiclient.LocalNodeID }

func (m Model) unrecordedNotice() string {
	const msg = "This is the control plane server, not an enrolled node: it cannot be cordoned or drained."
	if len(m.nodes) > 1 {
		return msg
	}
	return msg + " It is the only server, so its apps have nowhere to move. Add one with `" + orDash(m.opts.Prog) + " nodes join-token`."
}

// prepareNode opens the typed-name confirmation, or the drain plan first for a drain.
func (m Model) prepareNode(kind actionKind, name string) (tea.Model, tea.Cmd) {
	if m.opts.ReadOnly {
		m.notice, m.noticeErr = readOnlyNotice, true
		return m, nil
	}
	n, ok := m.findNode(name)
	if !ok {
		return m, nil
	}
	if n.unrecorded() {
		m.notice, m.noticeErr = m.unrecordedNotice(), true
		return m, nil
	}
	if kind == actDrain {
		return m.openDrain(n)
	}
	p := pendingAction{kind: kind, app: name, nodeID: n.ID, summary: actionVerbs[kind] + " node " + clean(name)}
	m.pending, m.mode, m.input = &p, modeConfirm, ""
	return m, nil
}

func isNodeAction(kind actionKind) bool {
	return kind == actCordon || kind == actUncordon
}

// DrainItem is one resource on a draining node; an empty Target means it stays.
type DrainItem struct{ Kind, Name, Target, Reason string }

// DrainPlan is the read-only preview of a drain.
type DrainPlan struct {
	Moves, Stays int
	Items        []DrainItem
}

// DrainMove is the progress of one move of a drain.
type DrainMove struct{ Kind, Name, Status, Error string }

// DrainState is a started drain.
type DrainState struct {
	ID, Status, Error string
	Done              bool
	Moves             []DrainMove
	Blocked           []DrainItem
}

type drainState struct {
	nodeID, node      string
	seq               int
	loading, starting bool
	err               string
	plan              *DrainPlan
	job               *DrainState
}

type (
	drainPlanMsg struct {
		seq, gen int
		plan     DrainPlan
		err      error
	}
	drainMsg struct {
		seq, gen int
		job      DrainState
		err      error
	}
	drainPollMsg struct{ seq, gen int }
)

// openDrain shows the drain screen and fetches the plan; nothing changes yet.
func (m Model) openDrain(n NodeRow) (tea.Model, tea.Cmd) {
	m.screen, m.detailKind, m.detailName = screenDrain, LogDatabase, n.Name
	m.drain = drainState{nodeID: n.ID, node: n.Name, seq: m.drain.seq + 1, loading: true}
	api, ctx, gen, seq, id := m.api, m.ctx, m.gen, m.drain.seq, n.ID
	return m, func() tea.Msg {
		c, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		plan, err := api.DrainPlan(c, id)
		return drainPlanMsg{seq: seq, gen: gen, plan: plan, err: err}
	}
}

func (m Model) confirmDrain() Model {
	p := pendingAction{kind: actDrain, app: m.drain.node, nodeID: m.drain.nodeID, summary: "drain node " + clean(m.drain.node)}
	m.pending, m.mode, m.input, m.notice = &p, modeConfirm, "", ""
	return m
}

// canStartDrain is true once a plan is shown and no drain was started from it.
func (m Model) canStartDrain() bool {
	return m.screen == screenDrain && m.drain.plan != nil && m.drain.job == nil && !m.drain.starting
}

func (m Model) handleDrainPlan(msg drainPlanMsg) Model {
	if msg.gen != m.gen || msg.seq != m.drain.seq {
		return m
	}
	m.drain.loading = false
	if msg.err != nil {
		m.drain.err = clean(msg.err.Error())
		return m
	}
	m.drain.plan = &msg.plan
	// Do not steal the keyboard from another screen or prompt.
	if m.screen == screenDrain && m.mode == modeNormal {
		return m.confirmDrain()
	}
	return m
}

func (m Model) startDrain() tea.Cmd {
	api, ctx, gen, seq, id := m.api, m.ctx, m.gen, m.drain.seq, m.drain.nodeID
	return func() tea.Msg {
		c, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		job, err := api.StartDrain(c, id)
		return drainMsg{seq: seq, gen: gen, job: job, err: err}
	}
}

func (m Model) pollDrainLater() tea.Cmd {
	seq, gen := m.drain.seq, m.gen
	return tea.Tick(m.opts.Refresh, func(time.Time) tea.Msg { return drainPollMsg{seq: seq, gen: gen} })
}

func (m Model) handleDrainPoll(msg drainPollMsg) (tea.Model, tea.Cmd) {
	// Leaving the screen stops polling; the drain itself keeps running.
	if msg.gen != m.gen || msg.seq != m.drain.seq || m.screen != screenDrain || m.drain.job == nil {
		return m, nil
	}
	api, ctx, id := m.api, m.ctx, m.drain.job.ID
	return m, func() tea.Msg {
		c, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		job, err := api.DrainStatus(c, id)
		return drainMsg{seq: msg.seq, gen: msg.gen, job: job, err: err}
	}
}

func (m Model) handleDrain(msg drainMsg) (tea.Model, tea.Cmd) {
	if msg.gen != m.gen || msg.seq != m.drain.seq {
		return m, nil
	}
	first := m.drain.job == nil
	m.drain.starting = false
	if msg.err != nil {
		m.drain.err = clean(msg.err.Error())
		if first {
			m.notice, m.noticeErr = m.drain.err, true
			return m, nil
		}
		return m, m.pollDrainLater()
	}
	m.drain.err, m.drain.job = "", &msg.job
	var cmds []tea.Cmd
	// The nodes list shows the cordon, so refresh it when the drain starts and ends.
	if first || msg.job.Done {
		m.slowInFlight = true
		cmds = append(cmds, m.fetchSlow())
	}
	if !msg.job.Done {
		cmds = append(cmds, m.pollDrainLater())
	}
	return m, tea.Batch(cmds...)
}

func (m Model) drainLines() []string {
	out := []string{m.st.bold.Render("Drain node " + clean(m.drain.node))}
	if m.drain.err != "" {
		out = append(out, m.st.tone[ToneDanger].Render(truncate(m.drain.err, m.w)))
	}
	var rows []string
	switch {
	case m.drain.loading:
		return append(out, "Loading the drain plan...")
	case m.drain.job != nil:
		out = append(out, "status: "+clean(m.drain.job.Status))
		if m.drain.job.Error != "" {
			out = append(out, m.st.tone[ToneDanger].Render(truncate(clean(m.drain.job.Error), m.w)))
		}
		// Blocked resources come first so a short terminal still shows them.
		for _, b := range m.drain.job.Blocked {
			rows = append(rows, fmt.Sprintf("blocked  %s %s: %s", clean(b.Kind), clean(b.Name), clean(b.Reason)))
		}
		for _, mv := range m.drain.job.Moves {
			line := fmt.Sprintf("%s  %s %s", clean(mv.Status), clean(mv.Kind), clean(mv.Name))
			if mv.Error != "" {
				line += ": " + clean(mv.Error)
			}
			rows = append(rows, line)
		}
	case m.drain.plan != nil:
		out = append(out, fmt.Sprintf("plan: %d to move, %d staying", m.drain.plan.Moves, m.drain.plan.Stays))
		if m.drain.starting {
			out = append(out, "Starting the drain...")
		}
		var moves []string
		for _, it := range m.drain.plan.Items {
			if it.Target == "" {
				rows = append(rows, fmt.Sprintf("stays  %s %s: %s", clean(it.Kind), clean(it.Name), orDash(clean(it.Reason))))
				continue
			}
			moves = append(moves, fmt.Sprintf("moves  %s %s -> %s", clean(it.Kind), clean(it.Name), clean(it.Target)))
		}
		rows = append(rows, moves...)
	}
	// The body is h-4 lines; keep one for the count of what did not fit.
	if room := max(m.h-4-len(out)-1, 1); len(rows) > room {
		rows = append(rows[:room:room], fmt.Sprintf("... %d more, see: %s nodes drains %s", len(rows)-room, orDash(m.opts.Prog), clean(m.drain.nodeID)))
	}
	return append(out, rows...)
}
