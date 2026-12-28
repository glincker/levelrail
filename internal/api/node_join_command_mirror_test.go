package api

import (
	"context"
	"github.com/glincker/levelrail/internal/experimental"
	"strings"
	"testing"
)

func TestBuildJoinCommandsRegistryMirror(t *testing.T) {
	for _, tc := range []struct {
		name, prefix, wantImage string
	}{
		{"mirror set", "m.example.com", " m.example.com/ghcr.io/glincker/"},
		{"no mirror", "", " ghcr.io/glincker/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_REGISTRY_MIRROR_PREFIX", tc.prefix)
			rt, _ := newTestRouter(t)
			cmds := rt.buildJoinCommands(context.Background(), "cp:9443", "tok", "", "n1", false, joinDomain{})
			for _, c := range []string{cmds.Docker, cmds.Podman} {
				if !strings.Contains(c, tc.wantImage) {
					t.Errorf("command %q lacks %q", c, tc.wantImage)
				}
			}
			if tc.prefix == "" && strings.Contains(cmds.Docker, "m.example.com") {
				t.Error("unexpected mirror in command")
			}
		})
	}
}

func TestBuildJoinCommandsMacOSFlag(t *testing.T) {
	// Restore the package default (all on), not an empty set, or later tests see gated routes off.
	t.Cleanup(enableAllExperimental)
	rt, _ := newTestRouter(t)

	experimental.Set()
	if got := rt.buildJoinCommands(context.Background(), "cp:9443", "tok", "fp", "n1", false, joinDomain{}).MacOS; got != "" {
		t.Errorf("flag off: macos command %q, want empty", got)
	}

	experimental.Set(experimental.MacOSAgent)
	got := rt.buildJoinCommands(context.Background(), "cp:9443", "tok", "fp", "n1", false, joinDomain{Zone: "z1"}).MacOS
	if !strings.HasPrefix(got, "brew install glincker/tap/") {
		t.Errorf("macos command %q lacks brew line", got)
	}
	for _, want := range []string{"APP_CONTROL_PLANE_ADDR=cp:9443", "APP_JOIN_TOKEN=tok", "APP_CA_FINGERPRINT=fp"} {
		if !strings.Contains(got, want) {
			t.Errorf("macos command %q lacks %q", got, want)
		}
	}
	if strings.Contains(got, "sudo") {
		t.Error("macos command must not use sudo")
	}
	lines := strings.Split(got, "\n")
	if len(lines) != 3 {
		t.Fatalf("macos command has %d lines, want 3: %q", len(lines), got)
	}
	envFile, enrol := lines[1], lines[2]
	for _, want := range []string{"umask 077", "'APP_CONTROL_PLANE_ADDR=cp:9443'", "'APP_CA_FINGERPRINT=fp'", "_ZONE=z1'", ".env\")"} {
		if !strings.Contains(envFile, want) {
			t.Errorf("env file line %q lacks %q", envFile, want)
		}
	}
	if strings.Contains(envFile, "tok") || strings.Contains(envFile, "APP_JOIN_TOKEN") || strings.Count(got, "tok") != 1 {
		t.Errorf("join token must appear only on the enrol line: %q", got)
	}
	for _, want := range []string{"APP_NODE_NAME=n1", "_ZONE=z1", `APP_AGENT_IDENTITY_FILE="$(brew --prefix)/var/`} {
		if !strings.Contains(enrol, want) {
			t.Errorf("enrol line %q lacks %q", enrol, want)
		}
	}
	for _, want := range []string{" & p=$!; ", "while [ ! -s ", "kill -0 $p", `identity.json" ] && brew services restart `} {
		if !strings.Contains(enrol, want) {
			t.Errorf("enrol line %q does not hand over to the service, lacks %q", enrol, want)
		}
	}
	for _, l := range lines {
		if strings.HasPrefix(l, "#") {
			t.Errorf("comment line %q breaks a zsh paste", l)
		}
	}
}

func TestBuildJoinCommandsAgentDigest(t *testing.T) {
	digest := "sha256:" + strings.Repeat("ab", 32)
	for _, tc := range []struct {
		name, digest string
		pinned       bool
	}{
		{"digest set", digest, true},
		{"digest unset", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("LEVELRAIL_AGENT_IMAGE_DIGEST", tc.digest)
			rt, _ := newTestRouter(t)
			cmds := rt.buildJoinCommands(context.Background(), "cp:9443", "tok", "", "n1", false, joinDomain{})
			for _, c := range []string{cmds.Docker, cmds.Podman} {
				if got := strings.Contains(c, "@"+digest); got != tc.pinned {
					t.Errorf("command %q pinned=%v, want %v", c, got, tc.pinned)
				}
			}
		})
	}
}
