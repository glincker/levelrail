package incident

import "testing"

func TestConfigFromEnvBooleanSpellings(t *testing.T) {
	for v, want := range map[string]bool{"yes": true, "On": true, "1": true, "no": false, "off": false} {
		cfg, err := ConfigFromEnv(func(name string) (string, bool) {
			return v, name == "APP_MONITORS_ENABLED" || name == "APP_INCIDENTS_ENABLED"
		})
		if err != nil || cfg.Enabled != want {
			t.Errorf("%q: enabled = %v, err = %v", v, cfg.Enabled, err)
		}
	}
}
