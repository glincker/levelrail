package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

// ContextInfo is one saved context as the switcher shows it.
type ContextInfo struct {
	Name      string
	Host      string
	Protected bool
}

func (c ContextInfo) label() string {
	if c.Protected {
		return c.Name + "!"
	}
	return c.Name
}

// ctxLabel is the active context name, with "!" when protected; always in the header.
func (m Model) ctxLabel() string {
	return ContextInfo{Name: orDash(clean(m.opts.Profile)), Protected: m.opts.Protected}.label()
}

func (m Model) openSwitcher() Model {
	if len(m.opts.Contexts) == 0 || m.opts.Switch == nil {
		m.notice, m.noticeErr = "no saved contexts, create one with `"+m.opts.Prog+" context set <name>`", true
		return m
	}
	m.mode, m.ctxCursor = modeSwitch, 0
	for i, c := range m.opts.Contexts {
		if c.Name == m.opts.Profile {
			m.ctxCursor = i
		}
	}
	return m
}

func (m Model) keySwitch(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	n := len(m.opts.Contexts)
	switch msg.String() {
	case "esc", "q", "c":
		m.mode = modeNormal
	case "j", "down":
		m.ctxCursor = min(m.ctxCursor+1, n-1)
	case "k", "up":
		m.ctxCursor = max(m.ctxCursor-1, 0)
	case "enter":
		m.mode = modeNormal
		if m.ctxCursor >= 0 && m.ctxCursor < n {
			return m.switchTo(m.opts.Contexts[m.ctxCursor].Name)
		}
	}
	return m, nil
}

// switchTo rebuilds the whole model for another server: old requests are
// cancelled and nothing from the old server survives on screen.
func (m Model) switchTo(name string) (tea.Model, tea.Cmd) {
	if m.opts.Switch == nil {
		m.notice, m.noticeErr = "context switching is not available here", true
		return m, nil
	}
	if name == m.opts.Profile {
		m.notice, m.noticeErr = "already on context "+clean(name), false
		return m, nil
	}
	api, info, err := m.opts.Switch(name)
	if err != nil {
		m.notice, m.noticeErr = "could not switch: "+shortReason(err.Error()), true
		return m, nil
	}
	m.stopLogs()
	m.cancel()
	opts := m.opts
	opts.Profile, opts.Host, opts.Protected = info.Name, info.Host, info.Protected
	nm := New(m.root, api, opts)
	nm.w, nm.h, nm.view, nm.gen = m.w, m.h, m.view, m.gen+1
	nm.fastInFlight, nm.slowInFlight = true, true
	nm.notice = "switched to context " + info.label()
	if info.Protected {
		nm.notice += " (protected): actions still ask you to type the app name"
	}
	return nm, tea.Batch(nm.fetchFast(), nm.fetchSlow())
}

func (m Model) switchLines() []string {
	out := []string{m.st.bold.Render("Switch context") + m.st.muted.Render("  (! marks a protected context)")}
	for i, c := range m.opts.Contexts {
		cur := "  "
		if c.Name == m.opts.Profile {
			cur = "* "
		}
		line := fmt.Sprintf("%s%s  %s", cur, clean(c.label()), clean(c.Host))
		if i == m.ctxCursor {
			line = m.st.selected.Render("> " + strings.TrimPrefix(line, "  "))
		} else {
			line = "  " + line
		}
		out = append(out, line)
	}
	return out
}
