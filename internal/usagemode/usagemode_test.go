package usagemode

import (
	"os"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func TestNormalize(t *testing.T) {
	want := map[string]string{"": Hybrid, "nope": Hybrid, Server: Server, Home: Home, Hybrid: Hybrid, Computer: Computer}
	for _, v := range Legacy {
		want[v] = Hybrid
	}
	for in, out := range want {
		if got := Normalize(in); got != out {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, out)
		}
	}
}

func TestWebListsMatch(t *testing.T) {
	src, err := os.ReadFile("../../web/src/lib/usage/modes.ts")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{"MODES": All, "LEGACY_MODES": Legacy} {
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
