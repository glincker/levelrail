package runtimesettings

import "testing"

func TestNewSharesRegistrySnapshot(t *testing.T) {
	a, b := New(nil, nil), New(nil, nil)
	if &a.defs[0] != &b.defs[0] {
		t.Fatal("live services must share one definitions copy")
	}
	if len(a.defs) != len(Definitions()) || len(a.index) != len(a.defs) {
		t.Fatalf("snapshot size: defs %d index %d registry %d", len(a.defs), len(a.index), len(Definitions()))
	}
}
