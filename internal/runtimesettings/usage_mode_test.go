package runtimesettings

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestNormalizeUsageMode(t *testing.T) {
	want := map[string]string{"": ModeHybrid, "nope": ModeHybrid, ModeServer: ModeServer, ModeHome: ModeHome, ModeHybrid: ModeHybrid, ModeComputer: ModeComputer}
	for _, v := range LegacyUsageModes {
		want[v] = ModeHybrid
	}
	for in, out := range want {
		if got := NormalizeUsageMode(in); got != out {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, out)
		}
	}
}

func TestWebUsageModesMatch(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/usage/modes.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{"MODES": UsageModes, "LEGACY_MODES": LegacyUsageModes} {
		m := regexp.MustCompile(`export const ` + name + ` = \[([^\]]*)\]`).FindSubmatch(src)
		if m == nil {
			t.Fatalf("%s not found in modes.ts", name)
		}
		var got []string
		for _, q := range regexp.MustCompile(`'([^']+)'`).FindAllStringSubmatch(strings.TrimSpace(string(m[1])), -1) {
			got = append(got, q[1])
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
}
