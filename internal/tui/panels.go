package tui

import (
	"fmt"
	"regexp"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

const (
	defaultBackoffBase   = 2 * time.Second
	defaultBackoffMax    = 30 * time.Second
	defaultBackoffJitter = 0.2
	reasonMaxWidth       = 60
	spinnerFrames        = `|/-\`
)

var (
	fastSections = []string{SecApps, SecDeploys, SecAttention}
	slowSections = []string{SecDatabases, SecNodes, SecDomains, SecBackups}
)

// panelState is what one panel shows; words and symbols carry it, never color alone.
type panelState int

const (
	panelLoading panelState = iota
	panelReady
	panelStale
	panelOffline
	panelError
)

// panel is one section's own fetch history, so a failing panel never touches the others.
type panel struct {
	loaded    bool
	lastOK    time.Time
	failSince time.Time
	nextRetry time.Time
	failures  int
	reason    string
	auth      bool
}

func copyPanels(in map[string]panel) map[string]panel {
	out := make(map[string]panel, len(in)+1)
	for k, v := range in {
		out[k] = v
	}
	return out
}

func (m Model) panelState(sec string) panelState {
	p, ok := m.panels[sec]
	switch {
	case !ok || (!p.loaded && p.failures == 0):
		return panelLoading
	case p.failures == 0:
		return panelReady
	case p.auth:
		return panelError
	case p.loaded && p.failures == 1:
		return panelStale
	}
	return panelOffline
}

// backoff doubles per failure from base up to max, then shaves up to jitter off.
func (m Model) backoff(failures int) time.Duration {
	d := m.opts.BackoffBase
	for i := 1; i < failures && d < m.opts.BackoffMax; i++ {
		d *= 2
	}
	if d > m.opts.BackoffMax {
		d = m.opts.BackoffMax
	}
	return d - time.Duration(float64(d)*m.opts.BackoffJitter*m.opts.Rand())
}

// groupDue reports whether a fetch for these sections can do useful work now.
func (m Model) groupDue(secs []string) bool {
	now := m.opts.Now()
	for _, s := range secs {
		if p := m.panels[s]; p.failures == 0 || !now.Before(p.nextRetry) {
			return true
		}
	}
	return false
}

func isFastView(v viewID) bool { return v == viewApps || v == viewDeploys || v == viewAlerts }

// forceRefresh retries the focused panel now, ignoring its backoff deadline.
func (m Model) forceRefresh() (Model, tea.Cmd) {
	sec := m.sectionOf(m.view)
	m.panels = copyPanels(m.panels)
	if p, ok := m.panels[sec]; ok && p.failures > 0 {
		p.nextRetry = time.Time{}
		m.panels[sec] = p
	}
	name := strings.ToLower(viewNames[m.view])
	if isFastView(m.view) {
		if m.fastInFlight {
			m.notice, m.noticeErr = "a refresh of "+name+" is already running", false
			return m, nil
		}
		m.fastInFlight = true
		m.notice, m.noticeErr = "refreshing "+name+"...", false
		return m, m.fetchFast()
	}
	if m.slowInFlight {
		m.notice, m.noticeErr = "a refresh of "+name+" is already running", false
		return m, nil
	}
	m.slowInFlight = true
	m.notice, m.noticeErr = "refreshing "+name+"...", false
	return m, m.fetchSlow()
}

var (
	urlPattern   = regexp.MustCompile(`https?://\S+`)
	tokenPattern = regexp.MustCompile(`[A-Za-z0-9_\-]{24,}`)
	hostPattern  = regexp.MustCompile(`\b(?:\d{1,3}\.){3}\d{1,3}(?::\d+)?\b|\blocalhost:\d+\b`)
)

// shortReason reduces a transport error to a short phrase with no URL, address or token.
func shortReason(msg string) string {
	l := strings.ToLower(msg)
	switch {
	case strings.Contains(l, "refused"):
		return "connection refused"
	case strings.Contains(l, "timeout") || strings.Contains(l, "deadline") || strings.Contains(l, "timed out"):
		return "timed out"
	case strings.Contains(l, "no such host"):
		return "host not found"
	case authFailure(msg):
		return "not authorized, check your token"
	}
	s := clean(msg)
	s = urlPattern.ReplaceAllString(s, "server")
	s = hostPattern.ReplaceAllString(s, "server")
	s = tokenPattern.ReplaceAllString(s, "[redacted]")
	return truncate(strings.TrimSpace(s), reasonMaxWidth)
}

func authFailure(msg string) bool {
	l := strings.ToLower(msg)
	return strings.Contains(l, "401") || strings.Contains(l, "403") ||
		strings.Contains(l, "unauthorized") || strings.Contains(l, "forbidden")
}

// span renders a duration coarsely: 7s, 3m, 2h.
func span(d time.Duration) string {
	switch {
	case d < time.Minute:
		return fmt.Sprintf("%ds", max(int(d/time.Second), 0))
	case d < time.Hour:
		return fmt.Sprintf("%dm", int(d/time.Minute))
	}
	return fmt.Sprintf("%dh", int(d/time.Hour))
}

func (m Model) retryText(p panel) string {
	if wait := p.nextRetry.Sub(m.opts.Now()); wait > 0 {
		return "retry in " + span(wait+time.Second-1)
	}
	return "retrying now"
}

// panelMarker is the one line above a degraded panel's last good rows.
func (m Model) panelMarker(sec string) string {
	p := m.panels[sec]
	now := m.opts.Now()
	switch m.panelState(sec) {
	case panelStale:
		return m.st.tone[ToneWarning].Render(fmt.Sprintf("~ stale, last updated %s ago (%s, %s), %s, r retries now", span(now.Sub(p.lastOK)), "showing last good data", p.reason, m.retryText(p)))
	case panelOffline:
		return m.st.tone[ToneDanger].Render(fmt.Sprintf("! offline since %s (%s), showing last good data, %s, r retries now", span(now.Sub(p.failSince)), p.reason, m.retryText(p)))
	case panelError:
		return m.st.tone[ToneDanger].Render(fmt.Sprintf("x error (%s), showing last good data, %s, r retries now", p.reason, m.retryText(p)))
	}
	return ""
}

// offlinePanel is the designed body for a panel that never loaded.
func (m Model) offlinePanel(name, sec string) []string {
	p := m.panels[sec]
	head := "! " + name + " offline"
	if m.panelState(sec) == panelError {
		head = "x " + name + " could not be loaded"
	}
	return []string{
		m.st.tone[ToneDanger].Render(head),
		"  what failed: " + p.reason,
		fmt.Sprintf("  attempt %d, %s", p.failures, m.retryText(p)),
		"  press r to retry now, or check the server with `" + m.opts.Prog + " whoami`",
	}
}

func (m Model) loadingText(name string) string {
	if m.opts.ReduceMotion {
		return "Loading " + name + " (waiting for the server)..."
	}
	return "Loading " + name + "... " + string(spinnerFrames[m.ticks%len(spinnerFrames)])
}
