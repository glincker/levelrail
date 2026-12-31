package main

import (
	"bytes"
	"sort"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/vmruntime"
)

// jsonExempt lists leaf commands that intentionally have no --json, each
// with the reason. Keep it short: a command that returns data or a status
// an agent would branch on belongs on --json, not in this list.
var jsonExempt = map[string]string{
	"prompt init bash":              "prints a shell snippet to eval, not data",
	"prompt init zsh":               "prints a shell snippet to eval, not data",
	"prompt init fish":              "prints a shell snippet to eval, not data",
	"bundle create":                 "offline operator tool, progress lines for a human and a file as the result",
	"bundle verify":                 "offline operator tool, exit code is the verdict",
	"bundle apply":                  "hands the terminal to the bundle installer",
	"bundle push":                   "streams per node progress for a human",
	"schema":                        "always prints JSON, no table form",
	"env run":                       "the child command owns stdout, so --json is refused",
	"config get":                    "prints one plain saved setting value",
	"config set":                    "edits a local settings file, no server data",
	"alias set":                     "edits a local config file, no server data",
	"addons pack sign":              "signs a local pack file and prints one line, no server data",
	"addons pack verify":            "checks a local pack file and prints one line, no server data",
	"alias list":                    "prints local config entries, no server data",
	"alias delete":                  "edits a local config file, no server data",
	"link":                          "writes or shows one local file path, no server data",
	"commands search":               "prints the best three usage lines for a person, offline",
	"completion install":            "writes a local shell script and prints the line to add",
	"clusters rbac":                 "prints Kubernetes manifests to apply, not data an agent branches on",
	"migrate coolify undo":          "prints a removal plan and asks for a typed confirmation before deleting data",
	"migrate dokploy undo":          "prints a removal plan and asks for a typed confirmation before deleting data",
	"pages init":                    "scaffolds local files and prints the paths it wrote, no data an agent branches on",
	"builder join":                  "host-local setup, prints one line",
	"builder start":                 "host-local lifecycle command, prints progress lines",
	"builder stop":                  "host-local lifecycle command, prints nothing on success",
	"builder logout":                "host-local cleanup, prints one line",
	"uninstall":                     "host-local removal with typed confirmations, --plan lists paths",
	"vm destroy":                    "alias of vm uninstall, host-local lifecycle command, prints one line",
	"vm restart":                    "host-local lifecycle command, prints the dashboard URL",
	"vm stop":                       "host-local lifecycle command, prints one line",
	"vm logs":                       "streams guest log text to the terminal, no data an agent branches on",
	"vm shell":                      "interactive guest shell, needs a TTY",
	"vm reset-password":             "shows a new password to a person once, never as data",
	"vm set":                        "host-local setting change, prints one line",
	"vm export":                     "host-local archive writer, prints the path and checksum",
	"vm reset":                      "host-local deletion, prints the deleted paths",
	"vm upgrade":                    "host-local lifecycle command, prints progress lines",
	"vm uninstall":                  "host-local deletion, prints the deleted paths",
	"vm docker-context":             "host-local helper, prints one socket path and one command",
	"vm autostart on":               "host-local setting change, prints where it was written",
	"vm autostart off":              "host-local setting change, prints one line",
	"vm autostart status":           "one line, vm status --json holds the result",
	"vm recheck":                    "host-local check, the exit code is the answer and vm status --json holds the result",
	"vm watch":                      "long running host-local watcher that logs lines",
	"vm config export":              "writes the file named on the command line, prints one line",
	"vm config apply":               "shows the changes and asks, the exit code is the answer",
	"vm import":                     "asks before restoring, the exit code is the answer",
	"vm share add":                  "host-local setting change, prints one line",
	"vm share rm":                   "host-local setting change, prints one line",
	"vm share list":                 "has --json, but its flags parse behind the experimental gate where this probe cannot see them (see vm_share_test)",
	"completion bash":               "prints a shell script meant to be sourced",
	"completion zsh":                "prints a shell script meant to be sourced",
	"completion fish":               "prints a shell script meant to be sourced",
	"completion powershell":         "prints a shell script meant to be sourced",
	"control-plane-backups help-dr": "prints a static runbook, no data to structure",
	"tui":                           "interactive full-screen UI, needs a TTY and has no machine output",
	"functions init":                "writes local starter files, no API call or data to structure",
	"functions dev":                 "runs a local container in the foreground, output is the handler logs",
	"functions runtimes":            "prints the static built-in runtime list, no API call",
}

func leafPaths(prefix []string, nodes map[string]*cmdNode) [][]string {
	var out [][]string
	for name, n := range nodes {
		path := append(append([]string{}, prefix...), name)
		if n == nil || len(n.Subs) == 0 {
			out = append(out, path)
			continue
		}
		out = append(out, leafPaths(path, n.Subs)...)
	}
	return out
}

func TestEveryLeafCommandSupportsJSON(t *testing.T) {
	t.Chdir(t.TempDir())
	setTestHome(t, t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	leaves := leafPaths(nil, cliCommandTree)
	sort.Slice(leaves, func(i, j int) bool { return strings.Join(leaves[i], " ") < strings.Join(leaves[j], " ") })
	var missing []string
	for _, leaf := range leaves {
		key := strings.Join(leaf, " ")
		var stdout, stderr bytes.Buffer
		lookup := func(k string) (string, bool) {
			if k == envAPIURL {
				return "http://127.0.0.1:1", true
			}
			// vm commands must not act on this computer; flags are parsed before the gate.
			if k == vmruntime.EnvEnabled {
				return "off", true
			}
			return "", false
		}
		run("levelrail-cli", append(append([]string{}, leaf...), "--json"), &stdout, &stderr, lookup)
		has := !strings.Contains(stdout.String()+stderr.String(), "flag provided but not defined: -json")
		var probeOut, probeErr bytes.Buffer
		run("levelrail-cli", append(append([]string{}, leaf...), "--no-such-flag-probe"), &probeOut, &probeErr, lookup)
		if !strings.Contains(probeOut.String()+probeErr.String(), "flag provided but not defined: -no-such-flag-probe") {
			has = false
		}
		reason, exempt := jsonExempt[key]
		switch {
		case has && exempt:
			t.Errorf("%q supports --json but is listed in jsonExempt (%s): remove it", key, reason)
		case !has && !exempt:
			missing = append(missing, key)
		}
	}
	for _, key := range missing {
		t.Errorf("%q has no --json flag: add it or list it in jsonExempt with a reason", key)
	}
	for key := range jsonExempt {
		found := false
		for _, leaf := range leaves {
			if strings.Join(leaf, " ") == key {
				found = true
			}
		}
		if !found {
			t.Errorf("jsonExempt entry %q is not a command", key)
		}
	}
}
