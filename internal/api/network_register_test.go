package api

import (
	"slices"
	"testing"
)

func TestBuildAddressRegisterInterfaceConflicts(t *testing.T) {
	got := buildAddressRegister([]registerClaim{
		{"10.0.0.2", addrSourceInterface, "node:a", "web1"},
		{"10.0.0.2", addrSourceInterface, "node:b", "web2"},
		{"203.0.113.7", addrSourceInterface, "node:a", "web1"},
		{"203.0.113.7", addrSourceGear, "gear:x", "router"},
	})
	if len(got) != 2 || got[0].Conflict || len(got[0].Owners) != 2 || !got[1].Conflict {
		t.Errorf("rows = %+v", got)
	}
}

func TestBuildAddressRegister(t *testing.T) {
	got := buildAddressRegister([]registerClaim{
		{"10.0.0.2:9443", addrSourceNode, "node:a", "web1"},
		{"10.0.0.2", addrSourceProvision, "node:a", "web1"},
		{"10.0.0.10", addrSourceGear, "gear:x", "router"},
		{"[::ffff:10.0.0.10]:80", addrSourceNode, "node:b", "web2"},
		{"127.0.0.1", addrSourceNode, "node:a", "web1"},
		{"127.0.0.1", addrSourceNode, "node:b", "web2"},
		{"NAS.local", addrSourceGear, "gear:y", "nas"},
		{"", addrSourceMesh, "node:a", "web1"},
	})
	want := []struct {
		addr, scope string
		conflict    bool
	}{
		{"10.0.0.2", addrScopePrivate, false},
		{"10.0.0.10", addrScopePrivate, true},
		{"127.0.0.1", addrScopeLoopback, false},
		{"nas.local", addrScopeHostname, false},
	}
	if len(got) != len(want) {
		t.Fatalf("rows = %+v", got)
	}
	for i, w := range want {
		if got[i].Address != w.addr || got[i].Scope != w.scope || got[i].Conflict != w.conflict {
			t.Errorf("row %d = %+v, want %+v", i, got[i], w)
		}
	}
	if s := addressScope("100.100.1.1"); s != addrScopeShared {
		t.Errorf("shared space scope = %q", s)
	}
}

func TestBuildAddressRegisterOwnerRefs(t *testing.T) {
	got := buildAddressRegister([]registerClaim{
		{"10.0.0.3", addrSourceNode, "node:a", "web1"},
		{"10.0.0.3", addrSourceMesh, "node:a", "web1"},
		{"10.0.0.3", addrSourceGear, "gear:x", "router"},
	})
	want := []registerOwner{{"gear", "x", "router"}, {"server", "a", "web1"}}
	if len(got) != 1 || !slices.Equal(got[0].OwnerRefs, want) {
		t.Errorf("rows = %+v", got)
	}
}
