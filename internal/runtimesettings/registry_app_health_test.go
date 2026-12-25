package runtimesettings

import "testing"

func TestAppHealthKeysAreLiveAndChecked(t *testing.T) {
	cases := map[string][2]string{
		KeyHealthReadyBudget:       {"1m", "0s"},
		KeyHealthLivenessInterval:  {"30s", "0s"},
		KeyHealthLivenessFailures:  {"3", "0"},
		KeyHealthStartupInterval:   {"5s", "0s"},
		KeyHealthStartupFailures:   {"30", "0"},
		KeyHealthMissingFileErrors: {"50", "-1"},
		KeyRestartBackoffBase:      {"5s", "2h"},
		KeyRestartBackoffMax:       {"2m", "48h"},
		KeyRestartQuarantineAfter:  {"8", "-1"},
		KeyRestartQuarantineWin:    {"10m", "48h"},
	}
	defs := map[string]Definition{}
	for _, d := range Definitions() {
		defs[d.Key] = d
	}
	for key, c := range cases {
		d, ok := defs[key]
		if !ok {
			t.Fatalf("%s is not registered", key)
		}
		if d.Default != c[0] || d.Apply != ApplyLive {
			t.Errorf("%s default %q apply %v, want %q live", key, d.Default, d.Apply, c[0])
		}
		if err := d.CheckValue(c[0]); err != nil {
			t.Errorf("%s rejects its own default: %v", key, err)
		}
		if err := d.CheckValue(c[1]); err == nil {
			t.Errorf("%s accepts %q, want it rejected", key, c[1])
		}
	}
}
