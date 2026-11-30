package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cliupdate"
	"github.com/glincker/levelrail/internal/version"
)

func TestSkew_Matrix(t *testing.T) {
	cases := []struct {
		name, cli, server string
		window            int
		want              skewVerdict
	}{
		{"equal", "1.5.16", "1.5.16", 0, skewNone},
		{"patch behind", "1.5.14", "1.5.16", 0, skewNotice},
		{"minor behind within window", "1.4.0", "1.5.0", 1, skewNotice},
		{"minor behind beyond window", "1.2.0", "1.5.0", 1, skewWarn},
		{"minor behind default window", "1.4.9", "1.5.0", skewMinorWindow, skewWarn},
		{"major differs", "1.0.1", "2.0.0", 1, skewWarn},
		{"cli newer", "1.6.0", "1.5.16", 0, skewNewer},
		{"cli major newer", "2.0.0", "1.5.16", 0, skewNewer},
		{"dev build", "dev", "1.5.16", 0, skewNone},
		{"unknown build", "unknown", "1.5.16", 0, skewNone},
		{"describe string", "v1.5.0-12-gabc1234", "1.5.0", 0, skewNone},
		{"unknown server version", "1.5.16", "", 0, skewNone},
		{"pre-release same core", "1.5.16-rc.1", "1.5.16", 0, skewNone},
		{"pre-release behind", "1.4.0-rc.1", "1.5.0", 0, skewWarn},
		{"v prefix mismatch", "v1.5.16", "1.5.16", 0, skewNone},
		{"v prefix behind", "v1.0.1", "1.5.16", 0, skewWarn},
	}
	for _, c := range cases {
		if got := evaluateSkew(c.cli, c.server, c.window); got != c.want {
			t.Errorf("%s: got %d, want %d", c.name, got, c.want)
		}
	}
}

func skewEnv(t *testing.T, extra map[string]string) func(string) (string, bool) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	old := version.Version
	version.Version = "1.0.1"
	oldCI, oldJSON := forceCI, errorsAsJSON
	forceCI, errorsAsJSON = false, false
	t.Cleanup(func() { version.Version, forceCI, errorsAsJSON = old, oldCI, oldJSON })
	return func(k string) (string, bool) {
		v, ok := extra[k]
		return v, ok
	}
}

func seedServer(t *testing.T, lookup func(string) (string, bool)) {
	t.Helper()
	dir, err := configDir("levelrail-cli-test")
	if err != nil {
		t.Fatal(err)
	}
	cliupdate.RecordServerVersion(dir, skewServerURL("levelrail-cli-test", lookup), "1.5.16")
}

func TestSkew_SilentInCIAndJSON(t *testing.T) {
	cases := []struct {
		name string
		env  map[string]string
		args []string
		tty  bool
	}{
		{"ci", map[string]string{"CI": "true"}, []string{"status"}, true},
		{"json flag", nil, []string{"status", "--json"}, true},
		{"non tty", nil, []string{"status"}, false},
		{"opt out", map[string]string{envNoUpdateCheck: "1"}, []string{"status"}, true},
		{"notices off", map[string]string{envUpdateNotices: "off"}, []string{"status"}, true},
		{"version verb", nil, []string{"version"}, true},
	}
	for _, c := range cases {
		lookup := skewEnv(t, c.env)
		seedServer(t, lookup)
		var buf bytes.Buffer
		maybeSkewWarn("levelrail-cli-test", c.args, &buf, c.tty, lookup, time.Now)
		if buf.Len() != 0 {
			t.Errorf("%s: expected silence, got %q", c.name, buf.String())
		}
	}
}

func TestSkew_WarnsOnceADay(t *testing.T) {
	lookup := skewEnv(t, map[string]string{"NO_COLOR": "1"})
	seedServer(t, lookup)
	clock := time.Date(2026, 11, 29, 9, 0, 0, 0, time.UTC)
	now := func() time.Time { return clock }
	args := []string{"status"}
	var first, second, third bytes.Buffer
	maybeSkewWarn("levelrail-cli-test", args, &first, true, lookup, now)
	maybeSkewWarn("levelrail-cli-test", args, &second, true, lookup, now)
	clock = clock.Add(25 * time.Hour)
	maybeSkewWarn("levelrail-cli-test", args, &third, true, lookup, now)
	if !strings.HasPrefix(first.String(), "warn:") || !strings.Contains(first.String(), "is 1.0.1, the server is 1.5.16") || !strings.Contains(first.String(), "next:") {
		t.Fatalf("first run: %q", first.String())
	}
	if second.Len() != 0 {
		t.Errorf("repeat within a day must be silent, got %q", second.String())
	}
	if third.Len() == 0 {
		t.Error("warning must return after 24 hours")
	}
}

func TestSkew_UnknownCommandExplains(t *testing.T) {
	lookup := skewEnv(t, map[string]string{"NO_COLOR": "1"})
	seedServer(t, lookup)
	old := cliProg
	cliProg = "levelrail-cli-test"
	t.Cleanup(func() { cliProg = old })
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", []string{"frobnicate"}, &out, &errb, lookup)
	if code != exitUsage {
		t.Fatalf("exit %d", code)
	}
	got := errb.String()
	if !strings.Contains(got, "this CLI is older than the server, run levelrail-cli-test update") || !strings.Contains(got, "next:") {
		t.Errorf("missing skew explanation: %q", got)
	}
}

func TestSkew_NoExtraRequests(t *testing.T) {
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	lookup := skewEnv(t, map[string]string{envLevelrailAPIURL: srv.URL})
	seedServer(t, lookup)
	var buf bytes.Buffer
	maybeSkewWarn("levelrail-cli-test", []string{"status"}, &buf, true, lookup, time.Now)
	if buf.Len() == 0 {
		t.Error("expected a warning from the cached version")
	}
	if n := hits.Load(); n != 0 {
		t.Errorf("skew check made %d requests", n)
	}
}
