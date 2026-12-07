package rolloutpolicy

import (
	"errors"
	"testing"
)

func TestGuardUsesTheResolvedBudget(t *testing.T) {
	env := func(string) string { return "" }
	var de *DisruptionError
	if err := Guard("web", "autoscale scale down", Policy{MinAvailable: "50%"}, env, 4, 4, 3); !errors.As(err, &de) || de.MinAvailable != 2 {
		t.Fatalf("want a breach of min_available 2, got %v", err)
	}
	if err := Guard("web", "autoscale scale down", Policy{MinAvailable: "50%"}, env, 4, 4, 2); err != nil {
		t.Fatalf("leaving exactly the floor must pass, got %v", err)
	}
}

func TestExtraEnforcedDefaultsOn(t *testing.T) {
	for v, want := range map[string]bool{"": true, "true": true, "false": false, "off": false, "0": false} {
		if got := ExtraEnforced(func(string) string { return v }); got != want {
			t.Errorf("ExtraEnforced(%q) = %v, want %v", v, got, want)
		}
	}
}
