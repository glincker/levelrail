package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const installSentinel = "sentinel-token-value-9f3a"

func installEnv(home string) func(string) (string, bool) {
	return func(k string) (string, bool) {
		switch k {
		case "HOME":
			return home, true
		case "LEVELRAIL_MCP_TOKEN", "CUSTOM_TOK":
			return installSentinel, true
		}
		return "", false
	}
}

func runInstall(t *testing.T, home string, args ...string) (string, string, int) {
	t.Helper()
	var out, errb bytes.Buffer
	code := runMCP("levelrail-cli", append([]string{"install"}, args...), &out, &errb, installEnv(home))
	return out.String(), errb.String(), code
}

func TestMCPInstallPrintEachClient(t *testing.T) {
	home := t.TempDir()
	want := map[string][]string{
		"cursor":         {"${env:LEVELRAIL_MCP_TOKEN}", `"url": "https://lr.example.org/mcp"`, "mcpServers"},
		"vscode":         {"${env:LEVELRAIL_MCP_TOKEN}", `"type": "http"`, `"servers"`},
		"claude-desktop": {"mcp-remote", "REPLACE_WITH_YOUR_TOKEN", "Authorization:${LEVELRAIL_MCP_TOKEN}"},
		"claude-code":    {"claude mcp add --transport http 'levelrail' 'https://lr.example.org/mcp'", "'Authorization: Bearer ${LEVELRAIL_MCP_TOKEN}'"},
	}
	for client, subs := range want {
		out, errb, code := runInstall(t, home, client, "--url", "https://lr.example.org")
		if code != exitOK {
			t.Fatalf("%s: code %d %s", client, code, errb)
		}
		for _, s := range subs {
			if !strings.Contains(out, s) {
				t.Errorf("%s: missing %q in %s", client, s, out)
			}
		}
		if strings.Contains(out+errb, installSentinel) {
			t.Errorf("%s: token value leaked", client)
		}
	}
	if _, err := os.Stat(filepath.Join(home, ".cursor")); err == nil {
		t.Fatal("dry run created files")
	}
}

func TestMCPInstallTokenEnvFlag(t *testing.T) {
	out, _, code := runInstall(t, t.TempDir(), "cursor", "--url", "https://x.test", "--token-env", "CUSTOM_TOK")
	if code != exitOK || !strings.Contains(out, "${env:CUSTOM_TOK}") || strings.Contains(out, installSentinel) {
		t.Fatalf("code %d out %s", code, out)
	}
	if _, _, c := runInstall(t, t.TempDir(), "cursor", "--token-env", "bad name"); c != exitUsage {
		t.Fatal("bad env name accepted")
	}
}

func TestMCPInstallPathTables(t *testing.T) {
	env := func(k string) (string, bool) {
		if k == "APPDATA" {
			return `C:\Users\u\AppData\Roaming`, true
		}
		return "", false
	}
	cases := []struct{ goos, client, want string }{
		{"darwin", "claude-desktop", filepath.Join("/h", "Library", "Application Support", "Claude", "claude_desktop_config.json")},
		{"linux", "claude-desktop", filepath.Join("/h", ".config", "Claude", "claude_desktop_config.json")},
		{"windows", "claude-desktop", filepath.Join(`C:\Users\u\AppData\Roaming`, "Claude", "claude_desktop_config.json")},
		{"darwin", "vscode", filepath.Join("/h", "Library", "Application Support", "Code", "User", "mcp.json")},
		{"linux", "vscode", filepath.Join("/h", ".config", "Code", "User", "mcp.json")},
		{"windows", "vscode", filepath.Join(`C:\Users\u\AppData\Roaming`, "Code", "User", "mcp.json")},
		{"linux", "cursor", filepath.Join("/h", ".cursor", "mcp.json")},
	}
	for _, c := range cases {
		if got := mcpInstallPath(c.goos, c.client, "/h", env); got != c.want {
			t.Errorf("%s %s: got %q want %q", c.goos, c.client, got, c.want)
		}
	}
}

func TestMCPInstallWriteMergeBackupForce(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".cursor", "mcp.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	orig := `{"zeta":1,"mcpServers":{"other":{"command":"x"},"levelrail":{"url":"old"}},"alpha":true}`
	if err := os.WriteFile(path, []byte(orig), 0o400); err != nil {
		t.Fatal(err)
	}
	if _, errb, code := runInstall(t, home, "cursor", "--url", "https://x.test", "--write", "--yes"); code != exitUsage || !strings.Contains(errb, "--force") {
		t.Fatalf("existing entry not refused: %d %s", code, errb)
	}
	if b, _ := os.ReadFile(path); string(b) != orig { //nolint:gosec // test temp path
		t.Fatal("file changed on refusal")
	}
	out, errb, code := runInstall(t, home, "cursor", "--url", "https://x.test", "--write", "--yes", "--force")
	if code != exitOK {
		t.Fatalf("code %d %s", code, errb)
	}
	got, _ := os.ReadFile(path) //nolint:gosec // test temp path
	s := string(got)
	if strings.Index(s, `"zeta"`) > strings.Index(s, `"mcpServers"`) || strings.Index(s, `"mcpServers"`) > strings.Index(s, `"alpha"`) || !strings.Contains(s, `"other"`) || !strings.Contains(s, "https://x.test/mcp") {
		t.Fatalf("merge lost keys or order: %s", s)
	}
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o400 {
		t.Fatalf("mode changed: %v", st.Mode())
	}
	baks, _ := filepath.Glob(path + ".bak-*")
	if len(baks) != 1 {
		t.Fatalf("backups: %v", baks)
	}
	if b, _ := os.ReadFile(baks[0]); string(b) != orig { //nolint:gosec // test temp path
		t.Fatal("backup differs from original")
	}
	if strings.Contains(out+errb+s, installSentinel) {
		t.Fatal("token value leaked")
	}
	var v map[string]any
	if json.Unmarshal(got, &v) != nil {
		t.Fatal("output is not JSON")
	}
}

func TestMCPInstallCreatesWith0600(t *testing.T) {
	home := t.TempDir()
	if _, errb, code := runInstall(t, home, "vscode", "--url", "https://x.test", "--write", "--yes"); code != exitOK {
		t.Fatalf("%d %s", code, errb)
	}
	p := mcpInstallPath(mcpInstallGOOS, "vscode", home, installEnv(home))
	st, err := os.Stat(p)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("stat %v %v", err, st)
	}
}

func TestMCPInstallInvalidJSONRefused(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".cursor", "mcp.json")
	_ = os.MkdirAll(filepath.Dir(path), 0o750)
	bad := "{ // comment\n \"mcpServers\": {} }"
	_ = os.WriteFile(path, []byte(bad), 0o600)
	_, errb, code := runInstall(t, home, "cursor", "--url", "https://x.test", "--write", "--yes")
	if code != exitUsage || !strings.Contains(errb, "not plain JSON") {
		t.Fatalf("%d %s", code, errb)
	}
	if b, _ := os.ReadFile(path); string(b) != bad { //nolint:gosec // test temp path
		t.Fatal("file modified")
	}
	if m, _ := filepath.Glob(path + ".bak-*"); len(m) != 0 {
		t.Fatal("backup made for refused write")
	}
}

func TestMCPInstallSymlinkEscapeRefused(t *testing.T) {
	home := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "mcp.json")
	_ = os.WriteFile(target, []byte("{}"), 0o600)
	if err := os.MkdirAll(filepath.Join(home, ".cursor"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(home, ".cursor", "mcp.json")); err != nil {
		t.Skip("symlinks unavailable")
	}
	_, errb, code := runInstall(t, home, "cursor", "--url", "https://x.test", "--write", "--yes")
	if code != exitUsage || !strings.Contains(errb, "outside your home") {
		t.Fatalf("file link: %d %s", code, errb)
	}
	// a linked parent directory must be refused too
	home2 := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(home2, ".cursor")); err != nil {
		t.Skip("symlinks unavailable")
	}
	_ = os.Remove(target)
	if _, _, code := runInstall(t, home2, "cursor", "--url", "https://x.test", "--write", "--yes"); code != exitUsage {
		t.Fatal("linked directory accepted")
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatal("wrote outside home")
	}
}

func TestMCPInstallClaudeCodeNoWriteAndJSON(t *testing.T) {
	home := t.TempDir()
	if _, _, code := runInstall(t, home, "claude-code", "--write", "--yes"); code != exitUsage {
		t.Fatal("claude-code --write accepted")
	}
	out, _, code := runInstall(t, home, "cursor", "--url", "https://x.test", "--json")
	var r mcpInstallResult
	if code != exitOK || json.Unmarshal([]byte(out), &r) != nil || r.Written || r.TokenEnv != "LEVELRAIL_MCP_TOKEN" || strings.Contains(out, installSentinel) {
		t.Fatalf("%d %s", code, out)
	}
}
