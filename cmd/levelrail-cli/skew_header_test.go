package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glincker/levelrail/internal/cliupdate"
)

func headerServer(t *testing.T, ver string, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if ver != "" && r.Header.Get("Authorization") != "" {
			w.Header().Set("X-Levelrail-Version", ver)
		}
		_, _ = w.Write([]byte(`[]`))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// runLikeMain mirrors main: run the command, then the skew check on success.
func runLikeMain(t *testing.T, args []string, lookup func(string) (string, bool)) string {
	t.Helper()
	oldProg, oldRaw := cliProg, rawLookupEnv
	cliProg, rawLookupEnv = "levelrail-cli-test", lookup
	t.Cleanup(func() { cliProg, rawLookupEnv = oldProg, oldRaw })
	var out, errb bytes.Buffer
	if code := run("levelrail-cli-test", args, &out, &errb, lookup); code != exitOK {
		t.Fatalf("exit %d: %s", code, errb.String())
	}
	var warn bytes.Buffer
	maybeSkewWarn("levelrail-cli-test", args, &warn, true, lookup, time.Now)
	return warn.String()
}

func stateMtime(t *testing.T) time.Time {
	t.Helper()
	dir, err := configDir("levelrail-cli-test")
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(filepath.Join(dir, "update-check.json"))
	if err != nil {
		return time.Time{}
	}
	return fi.ModTime()
}

func TestSkewHeader_LearnsOnFirstAuthenticatedCommand(t *testing.T) {
	var hits atomic.Int32
	srv := headerServer(t, "1.5.16", &hits)
	lookup := skewEnv(t, map[string]string{"NO_COLOR": "1", envLevelrailAPIURL: srv.URL, envLevelrailToken: "tok"})
	args := []string{"apps", "list"}
	first := runLikeMain(t, args, lookup)
	if !strings.HasPrefix(first, "warn:") || !strings.Contains(first, "the server is 1.5.16") {
		t.Fatalf("first run must warn from the header: %q", first)
	}
	if n := hits.Load(); n != 1 {
		t.Errorf("want exactly the command's own request, got %d", n)
	}
	m1 := stateMtime(t)
	if second := runLikeMain(t, args, lookup); second != "" {
		t.Errorf("second run within 24h must be silent: %q", second)
	}
	if !stateMtime(t).Equal(m1) {
		t.Error("same version and shown warning must not rewrite the file")
	}
}

func TestSkewHeader_SilentModesAndOptOut(t *testing.T) {
	cases := map[string]struct {
		env  map[string]string
		args []string
	}{
		"ci":   {map[string]string{"CI": "true"}, []string{"apps", "list"}},
		"json": {nil, []string{"apps", "list", "--json"}},
	}
	for name, c := range cases {
		var hits atomic.Int32
		srv := headerServer(t, "1.5.16", &hits)
		env := map[string]string{envLevelrailAPIURL: srv.URL, envLevelrailToken: "tok"}
		for k, v := range c.env {
			env[k] = v
		}
		lookup := skewEnv(t, env)
		if got := runLikeMain(t, c.args, lookup); got != "" {
			t.Errorf("%s: expected silence, got %q", name, got)
		}
	}
	var hits atomic.Int32
	srv := headerServer(t, "1.5.16", &hits)
	lookup := skewEnv(t, map[string]string{envLevelrailAPIURL: srv.URL, envLevelrailToken: "tok", envNoUpdateCheck: "1"})
	runLikeMain(t, []string{"apps", "list"}, lookup)
	if !stateMtime(t).IsZero() {
		t.Error("opt out must keep the CLI from writing the cache")
	}
}

func TestSkewHeader_ExplicitAnswerWinsAndHeaderUpdates(t *testing.T) {
	var hits atomic.Int32
	srv := headerServer(t, "1.5.17", &hits)
	lookup := skewEnv(t, map[string]string{envLevelrailAPIURL: srv.URL, envLevelrailToken: "tok"})
	seedServer(t, lookup)
	runLikeMain(t, []string{"apps", "list"}, lookup)
	if got := skewCached(t, lookup); got != "1.5.17" {
		t.Errorf("header must update a cached value, got %q", got)
	}
	recordServerVersion("levelrail-cli-test", srv.URL, "1.5.20")
	if got := skewCached(t, lookup); got != "1.5.20" {
		t.Errorf("explicit record must overwrite, got %q", got)
	}
}

func skewCached(t *testing.T, lookup func(string) (string, bool)) string {
	t.Helper()
	dir, err := configDir("levelrail-cli-test")
	if err != nil {
		t.Fatal(err)
	}
	return cliupdate.ServerVersionFor(dir, skewServerURL("levelrail-cli-test", lookup))
}
