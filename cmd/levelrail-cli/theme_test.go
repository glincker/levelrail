package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func runThemeCLI(t *testing.T, env map[string]string, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", args, &out, &errb, func(k string) (string, bool) { v, ok := env[k]; return v, ok })
	return code, out.String(), errb.String()
}

func TestTheme_CommandListShowSetPreview(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	themeFlag = ""

	code, out, _ := runThemeCLI(t, nil, "theme", "list")
	if code != exitOK || !strings.Contains(out, "* default") || !strings.Contains(out, "high-contrast") || !strings.Contains(out, "light") {
		t.Fatalf("list code=%d out=%q", code, out)
	}

	code, out, _ = runThemeCLI(t, nil, "theme", "show", "light")
	if code != exitOK || !strings.Contains(out, "ROLE") || !strings.Contains(out, "accent") {
		t.Fatalf("show code=%d out=%q", code, out)
	}

	code, out, errOut := runThemeCLI(t, nil, "theme", "set", "high-contrast")
	if code != exitOK || !strings.Contains(out, "high-contrast") {
		t.Fatalf("set code=%d out=%q err=%q", code, out, errOut)
	}
	code, out, _ = runThemeCLI(t, nil, "theme", "list", "--json")
	var rows []struct {
		Name   string `json:"name"`
		Active bool   `json:"active"`
	}
	if err := json.Unmarshal([]byte(out), &rows); err != nil || code != exitOK {
		t.Fatalf("list json code=%d err=%v out=%q", code, err, out)
	}
	for _, r := range rows {
		if r.Active != (r.Name == "high-contrast") {
			t.Errorf("saved theme not active: %+v", rows)
		}
	}

	// The env var beats the saved setting.
	_, out, _ = runThemeCLI(t, map[string]string{"LEVELRAIL_THEME": "light"}, "theme", "show", "--json")
	if !strings.Contains(out, `"name": "light"`) {
		t.Fatalf("env theme not used: %q", out)
	}

	// Preview is plain when stdout is not a terminal.
	code, out, _ = runThemeCLI(t, nil, "theme", "preview", "light")
	if code != exitOK || strings.Contains(out, "\x1b[") || !strings.Contains(out, "fail     check failed") {
		t.Fatalf("preview code=%d out=%q", code, out)
	}

	code, _, errOut = runThemeCLI(t, nil, "theme", "set", "neon")
	if code != exitValidation || !strings.Contains(errOut, "neon") {
		t.Fatalf("bad set code=%d err=%q", code, errOut)
	}

	code, _, errOut = runThemeCLI(t, map[string]string{"LEVELRAIL_THEME": "neon"}, "theme", "list")
	if code != exitOK || !strings.Contains(errOut, "unknown theme") {
		t.Fatalf("warning missing code=%d err=%q", code, errOut)
	}

	code, _, _ = runThemeCLI(t, nil, "theme", "set", "unset")
	if code != exitOK {
		t.Fatalf("unset code=%d", code)
	}
	if got := readSetting("levelrail-cli-test", settingTheme); got != "" {
		t.Fatalf("setting not cleared: %q", got)
	}
}

func TestTheme_FlagExtract(t *testing.T) {
	rest, v := extractThemeFlag([]string{"doctor", "--theme", "light", "--json"})
	if v != "light" || strings.Join(rest, " ") != "doctor --json" {
		t.Fatalf("got %v %q", rest, v)
	}
	rest, v = extractThemeFlag([]string{"auth", "preferences", "set", "--theme", "dark"})
	if v != "" || len(rest) != 5 {
		t.Fatalf("auth must keep its own --theme: %v %q", rest, v)
	}
}

func TestTheme_AccountSyncAndSet(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	themeFlag = ""
	var puts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			puts = append(puts, string(b))
		}
		_, _ = w.Write([]byte(`{"value":{"theme":"oled","density":"compact"}}`))
	}))
	t.Cleanup(srv.Close)

	if code, _, errOut := runThemeCLI(t, nil, "theme", "sync", "--api-url", srv.URL); code != exitOK {
		t.Fatalf("sync code=%d err=%q", code, errOut)
	}
	_, out, _ := runThemeCLI(t, nil, "theme", "show", "--json")
	if !strings.Contains(out, `"name": "oled"`) {
		t.Fatalf("cached account theme not used: %q", out)
	}
	// A local set does not beat the account cache, and says so.
	_, out, _ = runThemeCLI(t, nil, "theme", "set", "light")
	if !strings.Contains(out, "account theme oled still wins") {
		t.Fatalf("missing note: %q", out)
	}
	if code, _, errOut := runThemeCLI(t, nil, "theme", "set", "light", "--account", "--api-url", srv.URL); code != exitOK {
		t.Fatalf("set account code=%d err=%q", code, errOut)
	}
	if len(puts) != 1 || !strings.Contains(puts[0], `"theme":"light"`) || !strings.Contains(puts[0], `"density":"compact"`) {
		t.Fatalf("put body = %v", puts)
	}
	if code, _, _ := runThemeCLI(t, nil, "theme", "set", "high-contrast", "--account", "--api-url", srv.URL); code != exitValidation {
		t.Fatalf("cli-only theme must not go to the account, code=%d", code)
	}
}
