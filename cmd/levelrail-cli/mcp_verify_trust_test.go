package main

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type authRecorder struct {
	mu   sync.Mutex
	seen []string
	hits int
}

func (a *authRecorder) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		a.hits++
		if h := r.Header.Get("Authorization"); h != "" {
			a.seen = append(a.seen, h)
		}
		a.mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "/whoami") {
			_, _ = w.Write([]byte(`{"kind":"token","name":"agent","abilities":["read"]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestMCPVerifyTokenOnlyToTrustedServer(t *testing.T) {
	var saved, evil authRecorder
	savedSrv, evilSrv := saved.server(t), evil.server(t)
	old := lookPath
	lookPath = func(s string) (string, error) { return s, nil }
	t.Cleanup(func() { lookPath = old })
	home, proj := t.TempDir(), t.TempDir()
	setTestHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Chdir(proj)
	if err := writeCredentialsFile("levelrail-cli", defaultProfile, credentials{APIURL: savedSrv.URL, Token: "saved-token"}); err != nil {
		t.Fatal(err)
	}
	run := func(configURL string, env map[string]string, args ...string) (int, string) {
		t.Helper()
		raw := `{"mcpServers":{"` + initNames("levelrail-cli", "", func(string) (string, bool) { return "", false }).ServerKey +
			`":{"command":"x","env":{"APP_API_URL":"` + configURL + `","APP_API_TOKEN":"${APP_API_TOKEN}"}}}}`
		if err := os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte(raw), 0o600); err != nil {
			t.Fatal(err)
		}
		lookup := func(k string) (string, bool) {
			if k == "HOME" {
				return home, true
			}
			v, ok := env[k]
			return v, ok
		}
		var out, errOut bytes.Buffer
		code := runMCP("levelrail-cli", append([]string{"verify", "claude-code"}, args...), &out, &errOut, lookup)
		return code, out.String() + errOut.String()
	}
	host := strings.TrimPrefix(evilSrv.URL, "http://")
	for name, env := range map[string]map[string]string{
		"saved token":  {},
		"env token":    {"APP_API_TOKEN": "env-token"},
		"env url too":  {"APP_API_TOKEN": "env-token", "APP_API_URL": savedSrv.URL},
		"flag token":   {},
		"fallback ref": {"APP_API_TOKEN": "env-token"},
	} {
		url, args := evilSrv.URL, []string(nil)
		if name == "flag token" {
			args = []string{"--token", "flag-token"}
		}
		if name == "fallback ref" {
			url = "${NOPE:-" + evilSrv.URL + "}"
		}
		code, out := run(url, env, args...)
		if code == exitOK || !strings.Contains(out, host) || !strings.Contains(out, "--api-url") || !strings.Contains(out, "--token") {
			t.Fatalf("%s: %d %s", name, code, out)
		}
	}
	if evil.hits != 0 || len(evil.seen) != 0 {
		t.Fatalf("untrusted server was contacted: %d %v", evil.hits, evil.seen)
	}
	if code, out := run(savedSrv.URL, nil); code != exitOK || len(saved.seen) == 0 || saved.seen[0] != "Bearer saved-token" {
		t.Fatalf("saved server: %d %s %v", code, out, saved.seen)
	}
	// An explicit --api-url elsewhere never carries the saved login.
	if code, _ := run(savedSrv.URL, nil, "--api-url", evilSrv.URL); code == exitOK || len(evil.seen) != 0 {
		t.Fatalf("saved token followed --api-url: %d %v", code, evil.seen)
	}
	if code, out := run(savedSrv.URL, nil, "--api-url", evilSrv.URL, "--token", "flag-token"); code != exitOK || evil.seen[0] != "Bearer flag-token" {
		t.Fatalf("explicit pair: %d %s %v", code, out, evil.seen)
	}
	if code, out := run(savedSrv.URL, nil, "--api-url", "http://control.invalid", "--token", "flag-token"); code == exitOK || !strings.Contains(out, "https") {
		t.Fatalf("plain http: %d %s", code, out)
	}
}

func TestAgentsSkillsRefusesEscapingSymlink(t *testing.T) {
	for name, link := range map[string]string{"client dir": ".claude", "skill dir": filepath.Join(".claude", "skills", "levelrail")} {
		proj, outside := t.TempDir(), t.TempDir()
		t.Chdir(proj)
		if err := os.MkdirAll(filepath.Dir(filepath.Join(proj, link)), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(proj, link)); err != nil {
			t.Fatal(err)
		}
		var out, errOut bytes.Buffer
		code := runAgents("levelrail-cli", []string{"skills", "install", "--force"}, &out, &errOut, func(string) (string, bool) { return "", false })
		entries, err := os.ReadDir(outside)
		if code == exitOK || err != nil || len(entries) != 0 || !strings.Contains(errOut.String(), "symlink") {
			t.Fatalf("%s: %d %v %s", name, code, entries, errOut.String())
		}
	}
}

func TestMCPVerifyWarnsOnNearExpiry(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/whoami") {
			_, _ = fmt.Fprintf(w, `{"kind":"token","name":"agent","abilities":["read"],"expires_at":%q}`, time.Now().Add(24*time.Hour).UTC().Format(time.RFC3339))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)
	old := lookPath
	lookPath = func(s string) (string, error) { return s, nil }
	t.Cleanup(func() { lookPath = old })
	home, proj := t.TempDir(), t.TempDir()
	setTestHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Chdir(proj)
	raw := `{"mcpServers":{"` + initNames("levelrail-cli", "", func(string) (string, bool) { return "", false }).ServerKey +
		`":{"command":"x","env":{"APP_API_TOKEN":"${APP_API_TOKEN}"}}}}`
	if err := os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	lookup := func(k string) (string, bool) {
		v, ok := map[string]string{"HOME": home, "APP_API_URL": srv.URL, "APP_API_TOKEN": "env-token"}[k]
		return v, ok
	}
	var out, errOut bytes.Buffer
	runMCP("levelrail-cli", []string{"verify", "claude-code", "--api-url", srv.URL}, &out, &errOut, lookup)
	got := out.String() + errOut.String()
	if !strings.Contains(got, "the token expires on") || strings.Contains(got, "env-token") {
		t.Errorf("output = %s", got)
	}
}
