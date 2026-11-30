package application

import "testing"

func TestSpreadStateRetainDropsRemovedServices(t *testing.T) {
	h := NewSpreadHookState()
	h.set("gone", true)
	h.set("kept", true)
	h.Retain(map[string]bool{"kept": true})
	if h.get("gone") || !h.get("kept") {
		t.Fatalf("hook state after retain: gone=%v kept=%v", h.get("gone"), h.get("kept"))
	}
	in := NewSpreadInspectState()
	in.slot("gone")
	in.slot("kept")
	in.Retain(map[string]bool{"kept": true})
	if len(in.slots) != 1 || in.slots["kept"] == nil {
		t.Fatalf("inspect slots = %v", in.slots)
	}
}
