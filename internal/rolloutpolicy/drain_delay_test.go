package rolloutpolicy

import (
	"testing"
	"time"
)

func TestDrainDelayResolvesFromPolicyThenEnv(t *testing.T) {
	env := func(k string) string {
		if k == EnvDrainDelay {
			return "5s"
		}
		return ""
	}
	if got := Resolve(Policy{}, env, 2).DrainDelay; got != 5*time.Second {
		t.Fatalf("env default = %s, want 5s", got)
	}
	if got := Resolve(Policy{DrainDelay: "20s"}, env, 2).DrainDelay; got != 20*time.Second {
		t.Fatalf("own value = %s, want 20s", got)
	}
	if err := (Policy{DrainDelay: "soon"}).Validate(); err == nil {
		t.Fatal("a bad drain_delay passed validation")
	}
}
