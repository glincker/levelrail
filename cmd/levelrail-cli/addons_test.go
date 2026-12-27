package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const addonFixtureDir = "../../internal/addons/testdata/lang-de"

func runAddonsCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var out, errb bytes.Buffer
	code := run("levelrail-cli-test", append([]string{"addons"}, args...), &out, &errb, envMap())
	return code, out.String(), errb.String()
}

func TestAddonsValidateAcceptsDirAndPack(t *testing.T) {
	for _, p := range []string{addonFixtureDir, filepath.Join(addonFixtureDir, "pack.json")} {
		code, out, errs := runAddonsCLI(t, "validate", "--json", p)
		if code != exitOK {
			t.Fatalf("%s: exit %d %s", p, code, errs)
		}
		var res addonValidation
		if err := json.Unmarshal([]byte(out), &res); err != nil || !res.OK || res.ID != "lang-de" || res.Files == 0 {
			t.Fatalf("%s: result %q (%v)", p, out, err)
		}
	}
}

func TestAddonsValidateRejectsBadPacks(t *testing.T) {
	dir := t.TempDir()
	copyDir := filepath.Join(dir, "tampered")
	if err := os.MkdirAll(copyDir, 0o700); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(addonFixtureDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		b, err := os.ReadFile(filepath.Join(addonFixtureDir, e.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(e.Name(), ".json") && e.Name() != "pack.json" {
			b = append(b, ' ', ' ')
		}
		if err := os.WriteFile(filepath.Join(copyDir, e.Name()), b, 0o600); err != nil { //nolint:gosec // fixed fixture names in a temp dir
			t.Fatal(err)
		}
	}
	junk := filepath.Join(dir, "junk.pack.json")
	if err := os.WriteFile(junk, []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{copyDir, junk, filepath.Join(dir, "missing")} {
		code, _, errs := runAddonsCLI(t, "validate", p)
		if code == exitOK || errs == "" {
			t.Fatalf("%s: exit %d stderr %q, want a failure", p, code, errs)
		}
	}
}

func TestAddonsUsageErrors(t *testing.T) {
	if code, _, _ := runAddonsCLI(t); code != exitUsage {
		t.Fatalf("no subcommand: %d", code)
	}
	if code, _, _ := runAddonsCLI(t, "nope"); code != exitUsage {
		t.Fatalf("unknown subcommand: %d", code)
	}
}

func TestAddonsListEmptyShowsNextCommand(t *testing.T) {
	srv, _ := newRecordingServer(t, `[]`)
	code, out, errs := runAddonsCLI(t, "list", "--api-url", srv.URL, "--token", "t")
	if code != exitOK || !strings.Contains(out, "levelrail-cli-test addons index") || !strings.Contains(out, "levelrail-cli-test addons install ID") {
		t.Fatalf("exit %d out %q err %q", code, out, errs)
	}
	if code, out, _ = runAddonsCLI(t, "list", "--json", "--api-url", srv.URL, "--token", "t"); code != exitOK || strings.TrimSpace(out) != "[]" {
		t.Fatalf("json: exit %d out %q", code, out)
	}
}
