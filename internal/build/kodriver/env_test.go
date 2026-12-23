package kodriver

import (
	"slices"
	"strings"
	"testing"
)

func TestChildEnvDropsOnlyProxiesWithCredentials(t *testing.T) {
	names := []string{"HTTP_PROXY", "HTTPS_PROXY", "http_proxy", "https_proxy"}
	t.Setenv("NO_PROXY", ".corp")
	for value, kept := range map[string]bool{
		"http://proxy.corp:3128":              true,
		"proxy.corp:3128":                     true,
		"http://me:hunter2pw@proxy.corp:3128": false,
		"http://hunter2pw@proxy.corp:3128":    false,
		"me:hunter2pw@proxy.corp:3128":        false,
		"http://me:hunter2pw%zz@proxy.corp:1": false,
	} {
		for _, n := range names {
			t.Setenv(n, value)
		}
		env := childEnv()
		for _, n := range names {
			if got := slices.Contains(env, n+"="+value); got != kept {
				t.Errorf("%s=%s kept=%v, want %v", n, value, got, kept)
			}
		}
		if strings.Contains(strings.Join(env, "\n"), "hunter2pw") {
			t.Errorf("credentials of %s reached the build", value)
		}
		if !slices.Contains(env, "NO_PROXY=.corp") {
			t.Error("NO_PROXY was dropped")
		}
	}
}
