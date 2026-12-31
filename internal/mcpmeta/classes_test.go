package mcpmeta

import "testing"

func TestToolLabelsAreComplete(t *testing.T) {
	for name, m := range Tools {
		if m.Class == ClassUnset || m.Group == "" {
			t.Errorf("tool %q has no class or group", name)
		}
	}
	if _, ok := Lookup("no_such_tool"); ok {
		t.Error("unknown tool must not be found")
	}
}
