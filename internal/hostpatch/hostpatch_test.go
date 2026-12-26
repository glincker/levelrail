package hostpatch

import (
	"slices"
	"strings"
	"testing"

	"github.com/glincker/levelrail/internal/diagbundle"
)

func TestSplitPlanHoldsKernelAndRuntime(t *testing.T) {
	all := []Package{
		{Name: "openssl", Security: true},
		{Name: "linux-image-generic", Security: true, Kernel: true},
		{Name: "containerd", Security: true, ContainerRuntime: true},
		{Name: "vim"},
	}
	apply, held, other := SplitPlan(all, false)
	if len(apply) != 1 || apply[0].Name != "openssl" || len(held) != 2 || other != 1 {
		t.Fatalf("security plan = %v held %v other %d", apply, held, other)
	}
	apply, held, other = SplitPlan(all, true)
	if len(apply) != 4 || len(held) != 0 || other != 0 {
		t.Fatalf("full plan = %v held %v other %d", apply, held, other)
	}
}

func TestInstallArgvPinsVersionsAndDropsUnsafeSpecs(t *testing.T) {
	pkgs := []Package{
		{Name: "openssl", NewVersion: "3.0.1"},
		{Name: "-oAPT::Pre-Invoke=sh", NewVersion: "1"},
		{Name: "curl", NewVersion: "1; reboot"},
	}
	got := InstallArgv(ManagerAPT, BinAptGet, pkgs)
	if !slices.Contains(got, "--no-remove") || got[len(got)-1] != "openssl=3.0.1" || slices.Contains(got, "curl=1; reboot") {
		t.Fatalf("apt argv = %q", got)
	}
	got = InstallArgv(ManagerDNF, BinDNF, []Package{{Name: "openssl.x86_64", NewVersion: "1:3.0.7-2.el9"}})
	want := []string{BinDNF, "-y", "-q", "upgrade", "openssl-1:3.0.7-2.el9.x86_64"}
	if !slices.Equal(got, want) {
		t.Fatalf("dnf argv = %q", got)
	}
}

func TestParseCheckUpdateJoinsWrappedName(t *testing.T) {
	out := "a-very-long-package-name.x86_64\n                    1.2-3.el7    updates\nbash.x86_64 5.1-1 baseos\nObsoleting Packages\nold.x86_64 1 updates\n"
	got := ParseCheckUpdate(out)
	if len(got) != 2 || got[0].Name != "a-very-long-package-name.x86_64" || got[0].NewVersion != "1.2-3.el7" || got[1].Name != "bash.x86_64" {
		t.Fatalf("parsed = %+v", got)
	}
}

func TestParseUnitShowNeverReportsFailureAsSuccess(t *testing.T) {
	tests := []struct {
		out  string
		want UnitState
	}{
		{"ActiveState=active\nSubState=exited\nResult=success\nExecMainStatus=0\n", UnitState{Done: true}},
		{"ActiveState=failed\nResult=signal\nExecMainStatus=0\n", UnitState{Done: true, ExitCode: -1}},
		{"ActiveState=inactive\nLoadState=not-found\n", UnitState{Done: true, Lost: true, ExitCode: -1}},
		{"ActiveState=activating\nLoadState=loaded\n", UnitState{}},
	}
	for _, tt := range tests {
		if got := ParseUnitShow(tt.out); got != tt.want {
			t.Errorf("ParseUnitShow(%q) = %+v, want %+v", tt.out, got, tt.want)
		}
	}
}

func TestMaskOutputHidesCredentials(t *testing.T) {
	in := "Authorization: Bearer abc123\npassword=hunter2\nhttps://user:s3cret@mirror.example.com/repo"
	got := MaskOutput(in)
	for _, leak := range []string{"abc123", "hunter2", "s3cret"} {
		if strings.Contains(got, leak) {
			t.Errorf("leaked %q in %q", leak, got)
		}
	}
	if !strings.Contains(got, diagbundle.Redacted) {
		t.Errorf("no redaction marker in %q", got)
	}
}

func TestLastLinesMasksBeforeCutting(t *testing.T) {
	in := "-----BEGIN PRIVATE KEY-----\nMIIEfake\n-----END PRIVATE KEY-----\ndone"
	if got := LastLines(in, 3); strings.Contains(got, "MIIEfake") {
		t.Errorf("leaked key body in %q", got)
	}
}
