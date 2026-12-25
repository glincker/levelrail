package main

import (
	"bytes"
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/apiclient"
)

func TestAppsBuildSettingsUsage(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := runAppsBuildSettings("levelrail-cli", []string{"--help"}, &out, &errOut, func(string) (string, bool) { return "", false }); code != exitOK {
		t.Fatalf("help exit = %d", code)
	}
	if !strings.Contains(out.String(), "build-settings set <name>") {
		t.Fatalf("usage missing set verb: %s", out.String())
	}
	if code := runAppsBuildSettings("levelrail-cli", []string{"bogus"}, &out, &errOut, func(string) (string, bool) { return "", false }); code != exitUsage {
		t.Fatalf("unknown verb exit = %d", code)
	}
}

func TestBuildSettingsPlatforms(t *testing.T) {
	for in, want := range map[string][]string{"": {}, "amd64, linux/arm64": {"linux/amd64", "linux/arm64"}} {
		if got := parsePlatforms(in); got == nil || !slices.Equal(got, want) {
			t.Errorf("parsePlatforms(%q) = %#v, want %#v", in, got, want)
		}
	}
	if got := platformsText(apiclient.AppBuildSettings{PlatformsBlocked: "registry_off"}); !strings.Contains(got, "built-in registry, which is off") {
		t.Errorf("text without a registry = %q", got)
	}
}
