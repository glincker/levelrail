package hostpatch

import (
	"slices"
	"testing"
)

func TestSimulationExtras(t *testing.T) {
	dnf := "Upgrading:\n foo x86_64 2 updates 1 k\nRemoving:\n bar x86_64 1 @base 1 k\n\nTransaction Summary\nOperation aborted.\n"
	tests := []struct {
		name, manager, out string
		code               int
		planned, want      []string
		ok                 bool
	}{
		{"apt removal and new package", ManagerAPT, "Inst foo (2 Ubuntu [amd64])\nInst dep (1 Ubuntu [amd64])\nRemv gone [1]\n", 0,
			[]string{"foo"}, []string{"dep", "gone (remove)"}, true},
		{"apt failure", ManagerAPT, "E: broken", 100, nil, nil, false},
		{"dnf removal", ManagerDNF, dnf, 1, []string{"foo.x86_64"}, []string{"bar.x86_64 (removing)"}, true},
		{"dnf exit 1 without abort", ManagerDNF, "Error: nothing provides x\n", 1, nil, nil, false},
	}
	for _, tt := range tests {
		got, ok := SimulationExtras(tt.manager, tt.out, tt.code, tt.planned)
		if ok != tt.ok || !slices.Equal(got, tt.want) {
			t.Errorf("%s: got %q %v, want %q %v", tt.name, got, ok, tt.want, tt.ok)
		}
	}
}

func TestInstallSimArgvNeverAssumesYes(t *testing.T) {
	got := InstallSimArgv(ManagerDNF, []string{BinDNF, "-y", "-q", "upgrade", "foo-2.x86_64"})
	if want := []string{BinDNF, "--assumeno", "upgrade", "foo-2.x86_64"}; !slices.Equal(got, want) {
		t.Fatalf("dnf sim argv = %q", got)
	}
	got = InstallSimArgv(ManagerAPT, []string{BinAptGet, "install", "-y", "foo=2"})
	if want := []string{BinAptGet, "-s", "install", "-y", "foo=2"}; !slices.Equal(got, want) {
		t.Fatalf("apt sim argv = %q", got)
	}
}
