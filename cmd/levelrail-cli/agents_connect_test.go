package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentsSkillsInstallNoOverwrite(t *testing.T) {
	dir := t.TempDir()
	run := func(extra ...string) (int, string) {
		var out, errOut bytes.Buffer
		args := append([]string{"skills", "install", "--dir", dir}, extra...)
		code := runAgents("levelrail-cli", args, &out, &errOut, func(string) (string, bool) { return "", false })
		return code, out.String() + errOut.String()
	}
	if code, out := run(); code != exitOK {
		t.Fatalf("install: %d %s", code, out)
	}
	md := filepath.Join(dir, "levelrail", "SKILL.md")
	if err := os.WriteFile(md, []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, out := run(); code == exitOK || !strings.Contains(out, "--force") {
		t.Fatalf("expected conflict, got %d %s", code, out)
	}
	if b, _ := os.ReadFile(md); string(b) != "mine" { //nolint:gosec // temp dir path
		t.Fatal("file was overwritten without --force")
	}
	if code, out := run("--force"); code != exitOK {
		t.Fatalf("force: %d %s", code, out)
	}
	if b, _ := os.ReadFile(md); string(b) == "mine" { //nolint:gosec // temp dir path
		t.Fatal("--force did not overwrite")
	}
}

func TestMCPVerify(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if auth := r.Header.Get("Authorization"); auth != "" && auth != "Bearer good" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/whoami") {
			_, _ = w.Write([]byte(`{"kind":"token","name":"agent","abilities":["read"]}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer srv.Close()
	old := lookPath
	lookPath = func(s string) (string, error) { return s, nil }
	defer func() { lookPath = old }()

	home := t.TempDir()
	cfg := filepath.Join(home, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(cfg), 0o750); err != nil {
		t.Fatal(err)
	}
	env := map[string]string{"HOME": home, "APP_API_TOKEN": "good", "APP_API_URL": srv.URL}
	lookup := func(k string) (string, bool) { v, ok := env[k]; return v, ok }
	var out, errOut bytes.Buffer
	if code := runMCP("levelrail-cli", []string{"add", "codex", "--yes"}, &out, &errOut, lookup); code != exitOK {
		t.Fatalf("add: %d %s", code, errOut.String())
	}
	for token, wantOK := range map[string]bool{"good": true, "bad": false} {
		env["APP_API_TOKEN"] = token
		out.Reset()
		code := runMCP("levelrail-cli", []string{"verify", "codex", "--json"}, &out, &errOut, lookup)
		var res mcpVerifyResult
		if err := json.Unmarshal(out.Bytes(), &res); err != nil {
			t.Fatalf("json: %v %s", err, out.String())
		}
		if res.OK != wantOK || (code == exitOK) != wantOK {
			t.Fatalf("token %s: code %d result %+v", token, code, res)
		}
		if wantOK && (res.Clients[0].Mode != "agent-core" || res.Clients[0].Tools == 0) {
			t.Fatalf("mode or tool count: %+v", res.Clients[0])
		}
	}
}
