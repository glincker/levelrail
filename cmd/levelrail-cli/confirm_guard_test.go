package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// directPrompts counts the y/N questions each file asks itself instead of
// calling confirmAction. It may only shrink: a new confirmation uses confirmAction.
var directPrompts = map[string]int{
	"apps_create_interactive.go": 1,
	"apps_picker.go":             1,
	"apps_rollback.go":           1,
	"auth_server_pin.go":         2,
	"auto_update.go":             1,
	"cloudflare_hub.go":          1,
	"confirm.go":                 1,
	"connect_server.go":          1,
	"deploy_fix_offer.go":        1,
	"email.go":                   1,
	"import_guided.go":           1,
	"init_tune.go":               1,
	"mcp_add.go":                 1,
	"mcp_install.go":             1,
	"nodes_provisions.go":        1,
	"nodes_ssh_provision.go":     1,
	"ports_set.go":               1,
	"profile_default.go":         1,
	"setup_access.go":            1,
	"skew.go":                    1,
	"update.go":                  3,
}

func TestNoNewDirectTerminalPrompts(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f) //nolint:gosec // this package's own sources
		if err != nil {
			t.Fatal(err)
		}
		if n := strings.Count(string(src), "[y/N]"); n > directPrompts[f] {
			t.Errorf("%s asks %d y/N questions itself, allowed %d: use confirmAction", f, n, directPrompts[f])
		}
	}
}

func TestPromptsRefuseWhenInputIsDisabled(t *testing.T) {
	prev := ciMode
	ciMode = true
	defer func() { ciMode = prev }()
	for name, err := range map[string]error{
		"edit":      confirmYes(io.Discard, "Apply this change?"),
		"init":      confirmInit(io.Discard, 1),
		"restart":   confirmRestart(io.Discard),
		"node lost": confirmNodeLost(io.Discard, "n1"),
		"stack":     stackConfirm(io.Discard, "Roll back"),
	} {
		if err == nil || !strings.Contains(err.Error(), "--yes") {
			t.Errorf("%s: got %v, want a refusal that names --yes", name, err)
		}
	}
}
