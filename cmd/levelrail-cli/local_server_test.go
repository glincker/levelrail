//go:build unix

package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalServerFor(t *testing.T) {
	const prog = "localtools"
	t.Setenv("HOME", t.TempDir())
	t.Chdir(t.TempDir())
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o700); err != nil { //nolint:gosec // a directory needs the execute bit
		t.Fatal(err)
	}
	file := filepath.Join(dir, serverAddrFile)
	write := func(addr string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(file, []byte(addr+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(file, mode); err != nil {
			t.Fatal(err)
		}
	}
	env := map[string]string{envDataDir: dir}
	look := func(k string) (string, bool) { v, ok := env[k]; return v, ok }

	for addr, want := range map[string]string{
		":9000": "http://127.0.0.1:9000", "0.0.0.0:9000": "http://127.0.0.1:9000", "[::]:9000": "http://127.0.0.1:9000",
		"127.0.0.1:81": "http://127.0.0.1:81", "[::1]:81": "http://[::1]:81",
		"10.0.0.5:9000": "", "evil.example:80": "", "junk": "", ":0": "",
	} {
		write(addr, 0o600)
		if got := localServerFor("", prog, "default", look); got != want {
			t.Errorf("recorded %q: got %q, want %q", addr, got, want)
		}
	}

	write(":9000", 0o666)
	if got := localServerFor("", prog, "default", look); got != "" {
		t.Errorf("a file others can write was used: %q", got)
	}
	write(":9000", 0o600)
	if got := localServerFor("https://typed.example", prog, "default", look); got != "" {
		t.Errorf("a typed address was replaced: %q", got)
	}
	env[envAPIURL] = "https://env.example"
	if got := localServerFor("", prog, "default", look); got != "" {
		t.Errorf("the environment address was replaced: %q", got)
	}
	delete(env, envAPIURL)
	if err := writeCredentialsFile(prog, "default", credentials{Token: "t"}); err != nil {
		t.Fatal(err)
	}
	if got := localServerFor("", prog, "default", look); got != "" {
		t.Errorf("a saved token would go to a new address: %q", got)
	}
}

func TestPrintDashboardAddress(t *testing.T) {
	answer := `{"effective_url":"https://dash.example.com"}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") == "" || r.URL.Path != "/api/v1/settings/dashboard-url" {
			t.Errorf("asked %s without the login", r.URL.Path)
		}
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	var out bytes.Buffer
	printDashboardAddress(&out, srv.URL, "")
	if out.Len() != 0 {
		t.Errorf("signed out: printed %q", out.String())
	}
	printDashboardAddress(&out, srv.URL, "tok")
	if !strings.Contains(out.String(), "https://dash.example.com") {
		t.Errorf("no domain in %q", out.String())
	}
	for _, a := range []string{`{}`, `{"effective_url":"javascript:alert(1)"}`, `{"effective_url":"https://a@b"}`} {
		answer = a
		out.Reset()
		printDashboardAddress(&out, srv.URL, "tok")
		if out.Len() != 0 {
			t.Errorf("%s printed %q", a, out.String())
		}
	}
}
