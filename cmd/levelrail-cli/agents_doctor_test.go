package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAgentsDoctor(t *testing.T) {
	var saved authRecorder
	srv := saved.server(t)
	old := lookPath
	lookPath = func(s string) (string, error) { return s, nil }
	t.Cleanup(func() { lookPath = old })
	home, proj := t.TempDir(), t.TempDir()
	setTestHome(t, home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Chdir(proj)
	if err := writeCredentialsFile("levelrail-cli", defaultProfile, credentials{APIURL: srv.URL, Token: "saved-token"}); err != nil {
		t.Fatal(err)
	}
	lookup := func(k string) (string, bool) {
		if k == "HOME" {
			return home, true
		}
		return "", false
	}
	run := func(args ...string) (int, string) {
		var out, errOut bytes.Buffer
		code := runAgents("levelrail-cli", args, &out, &errOut, lookup)
		return code, out.String() + errOut.String()
	}
	expect := func(code, want int, out string, parts ...string) {
		t.Helper()
		if code != want {
			t.Fatalf("code = %d, want %d: %s", code, want, out)
		}
		for _, p := range parts {
			if !strings.Contains(out, p) {
				t.Errorf("output lacks %q: %s", p, out)
			}
		}
	}

	code, out := run("doctor")
	expect(code, exitValidation, out, "next: levelrail-cli mcp add claude-code", "next: levelrail-cli agents skills install claude-code")

	key := initNames("levelrail-cli", "", lookup).ServerKey
	raw := `{"mcpServers":{"` + key + `":{"command":"x","env":{"APP_API_URL":"` + srv.URL + `"}}}}`
	if err := os.WriteFile(filepath.Join(proj, ".mcp.json"), []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out = run("skills", "install")
	expect(code, exitOK, out)
	code, out = run("doctor")
	expect(code, exitOK, out, "[ok] signed in", "[ok] claude-code mcp entry", "[ok] claude-code skills", "[ok] claude-code tool profile")

	names, err := skillNames()
	if err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(proj, skillDirFor["claude-code"], names[0], "SKILL.md")
	if err := os.WriteFile(stale, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	code, out = run("doctor")
	expect(code, exitValidation, out, "is stale", "agents skills install claude-code --force")
	if got, err := os.ReadFile(filepath.Clean(stale)); err != nil || string(got) != "old" {
		t.Errorf("doctor wrote a skill file: %q %v", got, err)
	}
}
