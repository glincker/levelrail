package runtimecve

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func ids(r Result) []string {
	var out []string
	for _, a := range r.Matched {
		out = append(out, a.ID)
	}
	return out
}

func TestAssess(t *testing.T) {
	t.Setenv(EnvFile, "")
	table, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name, version, engine, os, want, target string
	}{
		{"old upstream", "1.1.11", "docker", "Ubuntu 24.04", StatusAffected, "1.3.7"},
		{"fixed line", "1.3.7", "docker", "Ubuntu 24.04", StatusNoneSeen, ""},
		{"tmpcopyup is podman only", "1.4.4", "docker", "Ubuntu 24.04", StatusNoneSeen, ""},
		{"podman tmpcopyup", "1.4.4", "podman", "Ubuntu 24.04", StatusAffected, "1.4.5"},
		{"eol line needs newer", "1.3.7", "podman", "", StatusAffected, "1.4.5"},
		{"release candidate", "1.4.0-rc.2", "docker", "", StatusAffected, "1.4.4"},
		{"distro suffix", "1.1.12-0ubuntu3.1", "docker", "Ubuntu 24.04", StatusUnknown, "1.3.7"},
		{"backporting os", "1.1.12", "docker", "Red Hat Enterprise Linux 9.4", StatusUnknown, "1.3.7"},
		{"newer than data", "1.9.0", "docker", "", StatusUnknown, ""},
		{"garbage", "dev", "docker", "", StatusUnknown, ""},
		{"empty", "", "docker", "", StatusUnknown, ""},
	}
	for _, c := range cases {
		got := table.Assess(Input{Version: c.version, Engine: c.engine, OS: c.os})
		if got.Status != c.want || got.Target != c.target {
			t.Errorf("%s: got %s target %q %v, want %s %q", c.name, got.Status, got.Target, ids(got), c.want, c.target)
		}
	}
	got := table.Assess(Input{Version: "1.1.11", Engine: "docker", OS: "Debian GNU/Linux 12"})
	if !slices.Contains(ids(got), "CVE-2024-21626") || got.Command == "" {
		t.Errorf("missing advisory or command: %v %q", ids(got), got.Command)
	}
	if slices.Contains(ids(table.Assess(Input{Version: "1.1.12", Engine: "docker"})), "CVE-2024-21626") {
		t.Error("1.1.12 fixes CVE-2024-21626")
	}
}

func TestLoadOverride(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.json")
	t.Setenv(EnvFile, path)
	if _, err := Load(); err == nil {
		t.Error("a missing file must fail")
	}
	for _, body := range []string{`{`, `{"newest_line":"1.6","advisories":[]}`, `{"newest_line":"1.6","advisories":[{"id":"x","introduced":"1.0.0","fixed":["bad"]}]}`} {
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(); err == nil {
			t.Errorf("%s: want error", body)
		}
	}
}
