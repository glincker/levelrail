package runtimesettings

import (
	"context"
	"testing"
)

func TestPluginEgressModeEnvSeed(t *testing.T) {
	for _, tc := range []struct{ env, want string }{{"", "proxy"}, {"proxy", "proxy"}, {"open", "open"}} {
		lookup := func(k string) (string, bool) {
			if k == "APP_PLUGIN_EGRESS_MODE" && tc.env != "" {
				return tc.env, true
			}
			return "", false
		}
		if got := New(nil, lookup).String(context.Background(), KeyPluginsEgressMode); got != tc.want {
			t.Fatalf("env %q: %q, want %q", tc.env, got, tc.want)
		}
	}
}
