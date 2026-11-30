package tui

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func clockModel(t *testing.T, c *clock, mut func(*Options)) Model {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	o := Options{
		Prog: "lr", Profile: "dev", Host: "dev.example.com:9100", Now: c.now,
		BackoffBase: 2 * time.Second, BackoffMax: 10 * time.Second, Rand: func() float64 { return 0 },
	}
	if mut != nil {
		mut(&o)
	}
	m := New(ctx, newFake(), o)
	m.w, m.h = 100, 20
	return m
}

func failApps(msg string) Fast {
	f := newFake().fast
	f.Errs = map[string]string{SecApps: msg}
	return f
}

func TestTUI_SwitchContext(t *testing.T) {
	c := &clock{fixedNow}
	prod := newFake()
	prod.fast.Apps = []AppRow{{Name: "billing", Status: "Healthy", Tone: ToneSuccess}}
	m := clockModel(t, c, func(o *Options) {
		o.Contexts = []ContextInfo{{Name: "dev", Host: "dev.example.com"}, {Name: "prod", Host: "prod.example.com", Protected: true}}
		o.Switch = func(name string) (API, ContextInfo, error) {
			if name != "prod" {
				return nil, ContextInfo{}, errors.New("unknown")
			}
			return prod, o.Contexts[1], nil
		}
	})
	m = m.applyFast(newFake().fast).applySlow(newFake().slow)
	oldGen := m.gen
	if !strings.Contains(m.headerLine(), "ctx:dev") || strings.Contains(m.headerLine(), "ctx:dev!") {
		t.Fatalf("header %q", m.headerLine())
	}
	m, _ = press(m, "c")
	if m.mode != modeSwitch || !strings.Contains(strings.Join(m.switchLines(), "\n"), "prod!") {
		t.Fatalf("switcher not open or missing protected mark: %v", m.switchLines())
	}
	m, cmd := press(m, "j", "enter")
	if cmd == nil {
		t.Fatal("switch must start fetching the new server")
	}
	if len(m.apps) != 0 || len(m.nodes) != 0 || len(m.panels) != 0 {
		t.Fatal("old server data survived the switch")
	}
	if !strings.Contains(m.headerLine(), "ctx:prod!") || !strings.Contains(m.headerLine(), "prod.example.com") {
		t.Fatalf("header %q", m.headerLine())
	}
	if !strings.Contains(m.notice, "protected") || m.opts.ReadOnly {
		t.Fatalf("notice %q readonly %v", m.notice, m.opts.ReadOnly)
	}
	// A late reply from the old server is dropped, the new server's reply lands.
	next, _ := m.Update(fastMsg{data: newFake().fast, gen: oldGen})
	m = next.(Model)
	if len(m.apps) != 0 {
		t.Fatal("stale reply from the old server was applied")
	}
	next, _ = m.Update(m.fetchFast()())
	m = next.(Model)
	if len(m.apps) != 1 || m.apps[0].Name != "billing" {
		t.Fatalf("new server rows: %+v", m.apps)
	}
	if !strings.Contains(m.render(), "billing") || strings.Contains(m.render(), "web") {
		t.Fatalf("screen mixes servers:\n%s", m.render())
	}
}

func TestTUI_OfflinePanel(t *testing.T) {
	c := &clock{fixedNow}
	m := clockModel(t, c, nil).applyFast(newFake().fast)
	c.t = c.t.Add(10 * time.Second)
	m = m.applyFast(failApps("dial tcp 10.0.0.9:443: connection refused"))
	if len(m.apps) != 3 || m.panelState(SecApps) != panelStale {
		t.Fatalf("want 3 stale rows, got %d state %v", len(m.apps), m.panelState(SecApps))
	}
	out := m.render()
	if !strings.Contains(out, "stale") || !strings.Contains(out, "api") || !strings.Contains(out, "connection refused") {
		t.Fatalf("stale marker or rows missing:\n%s", out)
	}
	c.t = c.t.Add(5 * time.Second)
	m = m.applyFast(failApps("boom"))
	if m.panelState(SecApps) != panelOffline || !strings.Contains(m.render(), "offline since 5s") {
		t.Fatalf("want offline marker:\n%s", m.render())
	}
	m = m.applyFast(newFake().fast)
	if m.panelState(SecApps) != panelReady || strings.Contains(m.render(), "offline") || strings.Contains(m.render(), "stale") {
		t.Fatalf("reconnect did not clear the marker:\n%s", m.render())
	}

	// Never loaded: designed panel, short reason, next retry, no URL or token.
	n := clockModel(t, c, nil).applyFast(failApps(`Get "https://secret.example.org/v1/apps?token=abcdefghijklmnopqrstuvwxyz0123": EOF`))
	out = n.render()
	for _, want := range []string{"Apps offline", "what failed", "retry in 2s", "press r to retry now"} {
		if !strings.Contains(out, want) {
			t.Errorf("offline panel missing %q:\n%s", want, out)
		}
	}
	for _, bad := range []string{"secret.example.org", "abcdefghijklmnop", "https://"} {
		if strings.Contains(out, bad) {
			t.Errorf("offline panel leaks %q", bad)
		}
	}
}

func TestTUI_PerPanelIsolation(t *testing.T) {
	c := &clock{fixedNow}
	m := clockModel(t, c, nil).applyFast(newFake().fast)
	s := newFake().slow
	s.Errs = map[string]string{SecDatabases: "timeout"}
	m = m.applySlow(s)
	if m.panelState(SecDatabases) != panelOffline {
		t.Fatalf("databases state %v", m.panelState(SecDatabases))
	}
	for _, sec := range []string{SecApps, SecDeploys, SecAttention, SecNodes, SecDomains, SecBackups} {
		if m.panelState(sec) != panelReady {
			t.Errorf("%s should stay ready, got %v", sec, m.panelState(sec))
		}
	}
	m = m.switchView(viewNodes)
	if !strings.Contains(m.render(), "n1") {
		t.Fatalf("nodes panel blanked:\n%s", m.render())
	}
	m = m.switchView(viewDatabases)
	if !strings.Contains(m.render(), "Databases offline") || !strings.Contains(m.render(), "timed out") {
		t.Fatalf("databases panel:\n%s", m.render())
	}
}

func TestTUI_BackoffGrowsAndResets(t *testing.T) {
	c := &clock{fixedNow}
	m := clockModel(t, c, nil).applyFast(newFake().fast)
	var got []time.Duration
	for i := 0; i < 5; i++ {
		m = m.applyFast(failApps("boom"))
		p := m.panels[SecApps]
		got = append(got, p.nextRetry.Sub(c.t))
		// A failure before the deadline is not counted.
		before := p.failures
		m = m.applyFast(failApps("boom"))
		if m.panels[SecApps].failures != before {
			t.Fatal("failure before the retry deadline was counted")
		}
		if m.groupDue([]string{SecApps}) {
			t.Fatal("panel must not be due before its deadline")
		}
		c.t = p.nextRetry
		if !m.groupDue([]string{SecApps}) {
			t.Fatal("panel must be due at its deadline")
		}
	}
	want := []time.Duration{2 * time.Second, 4 * time.Second, 8 * time.Second, 10 * time.Second, 10 * time.Second}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("delays %v want %v", got, want)
	}
	m = m.applyFast(newFake().fast)
	if p := m.panels[SecApps]; p.failures != 0 || m.panelState(SecApps) != panelReady {
		t.Fatalf("success must reset: %+v", p)
	}
	m = m.applyFast(failApps("boom"))
	if d := m.panels[SecApps].nextRetry.Sub(c.t); d != 2*time.Second {
		t.Fatalf("delay after reset %v", d)
	}
	// Jitter only shortens the delay.
	j := clockModel(t, c, func(o *Options) { o.BackoffJitter = 0.5; o.Rand = func() float64 { return 1 } })
	if d := j.backoff(1); d != time.Second {
		t.Fatalf("jittered delay %v", d)
	}
}

func TestTUI_ForceRefreshKey(t *testing.T) {
	c := &clock{fixedNow}
	m := clockModel(t, c, nil).applyFast(newFake().fast)
	m = m.applyFast(failApps("boom"))
	if m.groupDue([]string{SecApps}) {
		t.Fatal("setup: panel should be waiting")
	}
	m, cmd := press(m, "r")
	if cmd == nil || !m.fastInFlight || !strings.Contains(m.notice, "refreshing apps") || !m.groupDue([]string{SecApps}) {
		t.Fatalf("r on a stale panel must retry now: cmd=%v notice=%q", cmd != nil, m.notice)
	}
	if _, again := press(m, "R"); again != nil {
		t.Fatal("a second refresh must not start while one is in flight")
	}
	// R also refreshes a healthy slow panel.
	h := clockModel(t, c, nil).applyFast(newFake().fast).applySlow(newFake().slow).switchView(viewNodes)
	h, cmd = press(h, "R")
	if cmd == nil || !h.slowInFlight {
		t.Fatal("R must refresh the focused slow panel")
	}
	msg, ok := cmd().(slowMsg)
	if !ok || len(msg.data.Nodes) != 1 {
		t.Fatalf("refresh did not fetch slow data: %#v", msg)
	}
}

func TestTUI_ResizeKeepsLayout(t *testing.T) {
	c := &clock{fixedNow}
	f := newFake().fast
	for i := 0; i < 40; i++ {
		f.Apps = append(f.Apps, AppRow{Name: fmt.Sprintf("app-%02d", i), Status: "Healthy", Tone: ToneSuccess})
	}
	m := clockModel(t, c, nil).applyFast(f)
	for i := 0; i < 20; i++ {
		m, _ = press(m, "j")
	}
	key, off, cur := m.selectedKey(), m.offset, m.cursor
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 22})
	m = next.(Model)
	if m.selectedKey() != key || m.cursor != cur || m.offset != off {
		t.Fatalf("selection or scroll moved: %q %d %d -> %q %d %d", key, cur, off, m.selectedKey(), m.cursor, m.offset)
	}
	lines := strings.Split(m.render(), "\n")
	if len(lines) != 22 {
		t.Fatalf("want 22 lines, got %d", len(lines))
	}
	for _, l := range lines {
		if ansi.StringWidth(l) > 80 {
			t.Fatalf("line wider than 80: %q", l)
		}
	}
	for _, sz := range [][2]int{{10, 3}, {1, 1}, {0, 0}, {39, 30}, {200, 5}} {
		next, _ = m.Update(tea.WindowSizeMsg{Width: sz[0], Height: sz[1]})
		small := next.(Model)
		out := small.render()
		if sz[0] > 0 && sz[1] > 0 && strings.Contains(out, "\n") {
			t.Fatalf("%v: too small message must be one line:\n%s", sz, out)
		}
		if sz[0] >= 20 && !strings.Contains(out, "too small") {
			t.Fatalf("%v: %q", sz, out)
		}
		if small.cursor != cur {
			t.Fatalf("%v: cursor lost", sz)
		}
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if next.(Model).selectedKey() != key {
		t.Fatal("selection lost after growing back")
	}
}

func TestTUI_ReduceMotionAndNoColor(t *testing.T) {
	c := &clock{fixedNow}
	motion := clockModel(t, c, nil)
	a := motion.render()
	motion.ticks = 1
	if a == motion.render() {
		t.Fatal("loading spinner should animate when motion is on")
	}
	still := clockModel(t, c, func(o *Options) { o.ReduceMotion = true })
	b := still.render()
	still.ticks = 1
	if b != still.render() || strings.ContainsAny(b, `|/\`) && strings.Contains(b, "... ") {
		t.Fatalf("reduced motion must be static text:\n%s", b)
	}
	color := regexp.MustCompile(`\x1b\[(?:[0-9;]*;)?(?:3[0-9]|9[0-7]|4[0-79]|38|48)[;m]`)
	plain := clockModel(t, c, func(o *Options) { o.Color = false }).applyFast(newFake().fast)
	plain = plain.applyFast(failApps("boom"))
	out := plain.render()
	if color.MatchString(out) {
		t.Fatalf("NO_COLOR output has color codes: %q", out)
	}
	if !strings.Contains(out, "~ stale") {
		t.Fatalf("stale must read as words and a symbol:\n%s", out)
	}
}
