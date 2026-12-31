package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
	"github.com/glincker/levelrail/internal/setupguide"
)

func TestSetupCommandCoversEveryStep(t *testing.T) {
	for _, id := range setupguide.StepIDs() {
		cmd := setupCommand("levelrail-cli-test", string(id))
		if cmd == "" {
			t.Errorf("step %q has no command", id)
			continue
		}
		var words []string
		for _, w := range strings.Fields(setupManualCommands[string(id)]) {
			if strings.HasPrefix(w, "-") || strings.HasPrefix(w, "<") {
				break
			}
			words = append(words, w)
		}
		var out, errb bytes.Buffer
		code := run("levelrail-cli-test", append(words, "--help"), &out, &errb, envMap())
		if text := out.String() + errb.String(); code != exitOK || strings.Contains(text, "unknown") {
			t.Errorf("step %q: %v --help = %d:\n%s", id, words, code, text)
		}
	}
}

type setupDoFake struct {
	steps   []apiclient.SetupGuideStep
	next    string
	writes  []string
	backups []apiclient.ControlPlaneBackup
	// verifyOK is the verdict of the verify call.
	verifyOK bool
	// previews are served in turn, the last one repeats.
	previews []apiclient.Fix
	forbid   bool
	// notReady makes apply answer as a failed https probe does.
	notReady bool
}

func (f *setupDoFake) serve(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		send := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		isPreview := strings.HasSuffix(r.URL.Path, "/preview")
		if r.Method != http.MethodGet && !isPreview {
			if f.forbid {
				w.WriteHeader(http.StatusForbidden)
				send(map[string]string{"error": "root required"})
				return
			}
			f.writes = append(f.writes, r.Method+" "+r.URL.Path)
		}
		switch {
		case r.URL.Path == "/api/v1/setup/guide":
			send(apiclient.SetupGuideResource{Steps: f.steps, NextStep: f.next})
		case isPreview:
			p := f.previews[0]
			if len(f.previews) > 1 {
				f.previews = f.previews[1:]
			}
			send(p)
		case strings.HasSuffix(r.URL.Path, "/apply"):
			if f.notReady {
				send(apiclient.FixResult{Outcome: "skipped", Detail: "not answering", View: apiclient.Fix{Failing: true}})
				return
			}
			send(apiclient.FixResult{Outcome: "fixed", Detail: "saved"})
		case strings.HasSuffix(r.URL.Path, "/verify"):
			send(apiclient.ControlPlaneBackupVerification{OK: f.verifyOK, Checks: []apiclient.ControlPlaneBackupCheck{{Name: "checksum", OK: f.verifyOK, Detail: "mismatch"}}})
		case r.Method == http.MethodPost:
			f.steps[0].State = "done"
			send(apiclient.ControlPlaneBackup{Name: "cp-2", SizeBytes: 10})
		default:
			send(f.backups)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func runSetupDoCLI(url string, args ...string) (int, string) {
	var out, errb bytes.Buffer
	old := stdinSource
	stdinSource = strings.NewReader("")
	defer func() { stdinSource = old }()
	code := run("levelrail-cli-test", append(append([]string{"setup", "do"}, args...), "--api-url", url), &out, &errb, envMap())
	return code, out.String() + errb.String()
}

func todoStep(id string, blockedBy ...string) apiclient.SetupGuideStep {
	return apiclient.SetupGuideStep{ID: id, Title: id, State: "todo", Href: "/x/" + id, BlockedBy: blockedBy}
}

func TestSetupDo(t *testing.T) {
	https := apiclient.Fix{Failing: true, Detail: "dashboard URL is not set", Changes: []apiclient.FixChange{{Label: "Save https://a.example"}}}
	moved := apiclient.Fix{Failing: true, Detail: "dashboard URL is not set", Changes: []apiclient.FixChange{{Label: "Save https://b.example"}}}
	snapshot := []apiclient.ControlPlaneBackup{{Name: "cp-1", CreatedAt: "2026-01-01T00:00:00Z"}}

	cases := []struct {
		name   string
		fake   setupDoFake
		args   []string
		code   int
		writes int
		want   []string
	}{
		{name: "runs the open step and reports the new state",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("first_backup")}},
			args: []string{"--yes"}, code: exitOK, writes: 1, want: []string{"created cp-2", "first_backup is now: done"}},
		{name: "no confirmation writes nothing",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("first_backup")}},
			code: exitValidation, want: []string{"--yes"}},
		{name: "dry run writes nothing",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("first_backup")}},
			args: []string{"--dry-run", "--yes"}, code: exitOK, want: []string{"Snapshots now: 0", "nothing changed"}},
		{name: "blocked step names what comes first",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("first_backup", "backup_target")}},
			args: []string{"first_backup", "--yes"}, code: exitValidation, want: []string{"backup_target has to come first", "backup-targets create"}},
		{name: "failed check is not success",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("verified_restore")}, backups: snapshot},
			args: []string{"--yes"}, code: exitCheckFailed, writes: 1, want: []string{"never verified", "FAILED verification", "verified_restore is now: todo"}},
		{name: "unknown step",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("first_backup")}},
			args: []string{"nope"}, code: exitValidation, want: []string{"unknown setup step"}},
		{name: "server step this CLI does not know",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("new_thing")}, next: "new_thing"},
			code: exitOK, want: []string{"open /x/new_thing in the dashboard"}},
		{name: "manual step prints its command",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("teammate")}, next: "teammate"},
			code: exitOK, want: []string{"teams invites create org_default --role developer --email", "teams list"}},
		{name: "address is not changed on yes alone",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("public_address")}, previews: []apiclient.Fix{https}},
			args: []string{"--yes"}, code: exitValidation, want: []string{"https://a.example"}},
		{name: "named address step applies",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("public_address")}, previews: []apiclient.Fix{https}},
			args: []string{"public_address", "--yes"}, code: exitOK, writes: 1, want: []string{"fixed: saved"}},
		{name: "address plan that moved is refused",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("public_address")}, previews: []apiclient.Fix{https, moved}},
			args: []string{"public_address", "--yes"}, code: exitValidation, want: []string{"nothing was applied"}},
		{name: "nothing to apply sends the user to the https page",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("public_address")}, next: "public_address", previews: []apiclient.Fix{{Detail: "dashboard URL: not set"}}},
			code: exitOK, want: []string{"https address and save it there"}},
		{name: "blocked fix sends the user to the https page",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("public_address")}, next: "public_address", previews: []apiclient.Fix{{Failing: true, Blocked: "tried, still blocked"}}},
			args: []string{"public_address", "--yes"}, code: exitOK, want: []string{"still blocked", "https address and save it there"}},
		{name: "not ready probe is not success",
			fake: setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("public_address")}, previews: []apiclient.Fix{https}, notReady: true},
			args: []string{"public_address", "--yes"}, code: exitCheckFailed, writes: 1, want: []string{"not answering", "https address and save it there"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			f := c.fake
			code, out := runSetupDoCLI(f.serve(t), c.args...)
			if code != c.code || len(f.writes) != c.writes {
				t.Fatalf("code = %d want %d, writes = %v want %d\n%s", code, c.code, f.writes, c.writes, out)
			}
			for _, w := range c.want {
				if !strings.Contains(out, w) {
					t.Errorf("output missing %q:\n%s", w, out)
				}
			}
			if strings.Contains(out, "dashboard-url set") {
				t.Errorf("printed an unprobed command:\n%s", out)
			}
		})
	}
}

func TestSetupDoRefusedPermission(t *testing.T) {
	f := setupDoFake{steps: []apiclient.SetupGuideStep{todoStep("first_backup")}, forbid: true}
	code, out := runSetupDoCLI(f.serve(t), "--yes")
	if code == exitOK || !strings.Contains(out, "root required") {
		t.Fatalf("code = %d, out = %s", code, out)
	}
}
