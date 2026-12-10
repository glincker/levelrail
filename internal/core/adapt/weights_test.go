package adapt

import "testing"

func TestSpreadWeightFromEnv(t *testing.T) {
	for env, want := range map[string]int{"": 1, "0": 0, "3": 3, "-1": 1, "nope": 1} {
		t.Setenv(EnvRegionSpreadWeight, env)
		if got := spreadWeight(EnvRegionSpreadWeight); got != want {
			t.Errorf("%q = %d, want %d", env, got, want)
		}
	}
}
