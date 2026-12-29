package tui

import (
	"context"
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ApprovalRow is one deploy approval still waiting for a decision.
type ApprovalRow struct {
	ID          string
	App         string
	Action      string
	Image       string
	RequestedBy string
	ExpiresAt   string
	AlsoRemoves []string
}

type approvalsMsg struct {
	rows []ApprovalRow
	err  error
	gen  int
	seq  int
}

// openApprovals shows the waiting list and fetches it fresh.
func (m Model) openApprovals() (tea.Model, tea.Cmd) {
	// ref: a4d8623cf125
	m.mode, m.apCursor, m.approvals, m.apErr, m.apLoading = modeApprovals, 0, nil, "", true
	m.apSeq++
	api, ctx, gen, seq := m.api, m.ctx, m.gen, m.apSeq
	return m, func() tea.Msg {
		c, cancel := context.WithTimeout(ctx, actionTimeout)
		defer cancel()
		rows, err := api.Approvals(c)
		return approvalsMsg{rows: rows, err: err, gen: gen, seq: seq}
	}
}

func (m Model) applyApprovals(msg approvalsMsg) Model {
	if msg.gen != m.gen || msg.seq != m.apSeq {
		return m
	}
	m.apLoading, m.approvals, m.apCursor = false, msg.rows, 0
	if msg.err != nil {
		m.apErr = clean(msg.err.Error())
	}
	return m
}

func (m Model) keyApprovals(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(m.approvals)
	switch k := msg.String(); k {
	case "esc", "q":
		m.mode = modeNormal
	case "j", "down":
		m.apCursor = max(min(m.apCursor+1, n-1), 0)
	case "k", "up":
		m.apCursor = max(m.apCursor-1, 0)
	case "R":
		return m.openApprovals()
	case "y", "n":
		if m.opts.ReadOnly {
			m.notice, m.noticeErr = readOnlyNotice, true
			return m, nil
		}
		if m.apCursor < 0 || m.apCursor >= n {
			return m, nil
		}
		return m.decide(m.approvals[m.apCursor], k == "y"), nil
	}
	return m, nil
}

// decide asks for the typed app name to approve, or for a reason to reject.
func (m Model) decide(a ApprovalRow, approve bool) Model {
	p := pendingAction{kind: actApprove, app: a.App, deployID: a.ID}
	p.summary = "approve " + clean(a.Action) + " of " + clean(a.App)
	if a.Image != "" {
		p.summary += " (" + clean(a.Image) + ")"
	}
	if len(a.AlsoRemoves) > 0 {
		p.summary += ", also removes " + clean(strings.Join(a.AlsoRemoves, ", "))
	}
	m.pending, m.mode, m.input, m.notice = &p, modeConfirm, "", ""
	if !approve {
		p.kind, m.mode = actReject, modeReason
	}
	return m
}

func (m Model) keyReason(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch msg.Code {
	case tea.KeyEsc:
		m.mode, m.input, m.pending = modeNormal, "", nil
		m.notice, m.noticeErr = "cancelled", false
		return m, nil
	case tea.KeyEnter:
		p := m.pending
		reason := strings.TrimSpace(m.input)
		if p == nil || reason == "" {
			m.notice, m.noticeErr = "a reason is needed to reject", true
			return m, nil
		}
		p.reason = reason
		m.mode, m.input, m.pending = modeNormal, "", nil
		m.notice, m.noticeErr = "reject "+p.app+"...", false
		return m, m.runAction(*p)
	}
	m.input = typed(msg, m.input)
	return m, nil
}

func (m Model) approvalLines() []string {
	out := []string{m.st.bold.Render("Waiting deploy approvals")}
	switch {
	case m.apLoading:
		return append(out, "Loading approvals...")
	case m.apErr != "":
		return append(out, m.st.tone[ToneDanger].Render(truncate(m.apErr, m.w)))
	case len(m.approvals) == 0:
		return append(out, "Nothing is waiting for approval.")
	}
	// Keep the cursor on screen when the list is longer than the body.
	vis := max(m.h-6, 1)
	for i := max(m.apCursor-vis+1, 0); i < len(m.approvals) && len(out) <= vis; i++ {
		a := m.approvals[i]
		line := fmt.Sprintf("%s  %s  %s  by %s  expires %s", clean(a.App), clean(a.Action), orDash(clean(a.Image)), orDash(clean(a.RequestedBy)), orDash(clean(a.ExpiresAt)))
		line = truncate(line, m.w-2)
		if i == m.apCursor {
			out = append(out, m.st.selected.Render("> "+line))
		} else {
			out = append(out, "  "+line)
		}
	}
	return out
}
