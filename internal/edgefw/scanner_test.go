package edgefw

import (
	"net/http"
	"net/netip"
	"strconv"
	"testing"
	"time"
)

func TestScannerFlagsProbesAndMissingPages(t *testing.T) {
	const ip = "203.0.113.1"
	now := time.Now()
	visit := func(e *Engine, v Verdict, status int, paths ...string) {
		for _, p := range paths {
			e.Finished(get("a.test", p, ip), v, status, now)
		}
	}
	probes := []string{"/.git/config", "/blog/WP-login.php", "/server-status"}
	missing := make([]string, 40)
	for i := range missing {
		missing[i] = "/page" + strconv.Itoa(i)
	}
	tests := []struct {
		name string
		run  func(*Engine)
		want string
	}{
		{"three known bad paths", func(e *Engine) { visit(e, Verdict{}, 404, probes...) }, ScanKindProbe},
		{"already denied probes still count", func(e *Engine) { visit(e, Verdict{Action: ActionDeny, Reason: ReasonRule}, 403, probes...) }, ScanKindProbe},
		{"one path over and over", func(e *Engine) { visit(e, Verdict{}, 403, probes[0], probes[0], probes[0], probes[0]) }, ""},
		{"site owner on working pages", func(e *Engine) { visit(e, Verdict{}, 200, "/wp-login.php", "/wp-admin", "/xmlrpc.php") }, ""},
		{"burst of missing pages", func(e *Engine) { visit(e, Verdict{}, 404, missing...) }, ScanKindNotFound},
		{"a few missing pages", func(e *Engine) { visit(e, Verdict{}, 404, missing[:39]...) }, ""},
		{"always allowed client", func(e *Engine) { visit(e, Verdict{Action: ActionAllow}, 404, probes...) }, ""},
	}
	for _, tt := range tests {
		e := testEngine()
		tt.run(e)
		got := ""
		if l := e.Scanners.List(now); len(l) == 1 {
			got = l[0].Kind
		}
		if got != tt.want {
			t.Errorf("%s: kind = %q, want %q", tt.name, got, tt.want)
		}
		if len(e.Bans.List(now)) != 0 {
			t.Errorf("%s: suggest mode must not ban", tt.name)
		}
	}
}

func TestScannerBlockModeAndDismiss(t *testing.T) {
	now := time.Now()
	ip := netip.MustParseAddr("203.0.113.1")
	run := func(s Settings) *Engine {
		e := testEngine()
		e.SetSettings(s)
		for _, p := range []string{"/custom-a", "/custom-b", "/custom-c"} {
			e.Finished(get("a.test", p, ip.String()), Verdict{}, 404, now)
		}
		return e
	}
	s := DefaultSettings()
	s.ScannerPaths = []string{"/custom-a", "/custom-b", "/Custom-C"}
	e := run(s)
	if len(e.Scanners.List(now)) != 1 || !e.Scanners.Dismiss(ip, now) || len(e.Scanners.List(now)) != 0 {
		t.Fatal("a flagged client must be listed once and go away when dismissed")
	}
	for range 3 {
		e.Finished(get("a.test", "/custom-a", ip.String()), Verdict{}, 404, now)
	}
	if len(e.Scanners.seen) != 0 {
		t.Fatal("a dismissed client must stay quiet")
	}
	s.ScannerMode = ScanBlock
	if v := run(s).Evaluate(get("a.test", "/", ip.String()), now); v.Reason != ReasonBan {
		t.Fatalf("block mode verdict = %+v", v)
	}
	s.BansEnabled = false
	if s.Validate(DefaultLimits(), time.Hour, now) == nil {
		t.Fatal("block mode without bans would do nothing and must be refused")
	}
}

func TestScannerIgnoresCrossSiteRequests(t *testing.T) {
	now := time.Now()
	for site, banned := range map[string]bool{"cross-site": false, "same-origin": true, "": true} {
		e := testEngine()
		s := DefaultSettings()
		s.ScannerMode = ScanBlock
		e.SetSettings(s)
		for _, p := range []string{"/.git/config", "/wp-login.php", "/server-status"} {
			req := get("a.test", p, "203.0.113.1")
			req.Header = http.Header{"Sec-Fetch-Site": {site}}
			e.Finished(req, Verdict{}, 404, now)
		}
		if got := len(e.Bans.List(now)) == 1; got != banned {
			t.Errorf("Sec-Fetch-Site %q: banned = %v", site, got)
		}
	}
}

func TestScannerTableStaysCapped(t *testing.T) {
	l := DefaultLimits()
	l.ScanMaxClients = 10
	s := NewScanners(l)
	now := time.Now()
	for i := range 100 {
		s.observe(get("a.test", "/x", "203.0.113."+strconv.Itoa(i)), "", 404, now)
	}
	if len(s.seen) != 10 {
		t.Fatalf("tracked %d clients", len(s.seen))
	}
}
