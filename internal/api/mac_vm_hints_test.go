package api

import (
	"os"
	"testing"
)

func fakeManagedVM(t *testing.T) {
	t.Helper()
	old := modeReadFile
	t.Cleanup(func() { modeReadFile = old })
	modeReadFile = func(p string) ([]byte, error) {
		if p == managedMarkerPath {
			return []byte("runtime=lima\n"), nil
		}
		return nil, os.ErrNotExist
	}
	t.Setenv("APP_LOCAL_MODE", "1")
}

func macVMTestChecks() []doctorCheckResource {
	check := func(id, code, status, fix string) doctorCheckResource {
		return doctorCheckResource{CheckID: id, Code: code, Status: status, Fix: fix}
	}
	return []doctorCheckResource{
		check("firewall", "firewall", doctorStatusWarn, "sudo ufw enable"),
		check("network", "external_reachability_443", doctorStatusUnknown, ""),
		check("exposure", "exposure", doctorStatusWarn, ""),
		check("exposure", "exposure_local_db", doctorStatusWarn, ""),
		check("host_swap", "host_swap", doctorStatusWarn, ""),
		check("disk_space", "disk_space", doctorStatusFail, ""),
		check("certificates", "certificates", doctorStatusFail, ""),
		check("fd_headroom", "fd_headroom", doctorStatusWarn, "sudo systemctl edit docker"),
	}
}

func TestSplitMacVMChecks(t *testing.T) {
	t.Run("server keeps everything", func(t *testing.T) {
		t.Setenv("APP_LOCAL_MODE", "")
		in := macVMTestChecks()
		kept, hidden := splitMacVMChecks(in)
		if len(kept) != len(in) || len(hidden) != 0 || kept[len(kept)-1].Fix != "sudo systemctl edit docker" {
			t.Fatalf("kept %+v hidden %+v", kept, hidden)
		}
	})
	t.Run("managed VM", func(t *testing.T) {
		fakeManagedVM(t)
		kept, hidden := splitMacVMChecks(macVMTestChecks())
		var codes []string
		for _, c := range kept {
			codes = append(codes, c.Code)
		}
		if len(hidden) != 4 || len(codes) != 4 || codes[0] != "host_swap" || codes[1] != "disk_space" || codes[2] != "certificates" {
			t.Fatalf("kept %v hidden %d", codes, len(hidden))
		}
		if got := kept[3].Fix; got != "Run this inside the VM (`levelrail-cli vm shell`): sudo systemctl edit docker" {
			t.Fatalf("fix %q", got)
		}
	})
	t.Run("a joined node keeps the exposure summary", func(t *testing.T) {
		fakeManagedVM(t)
		kept, _ := splitMacVMChecks([]doctorCheckResource{
			{CheckID: "exposure", Code: "exposure", Status: doctorStatusWarn},
			{CheckID: "exposure", Code: "exposure_edge1_db", Status: doctorStatusWarn},
		})
		if len(kept) != 2 {
			t.Fatalf("kept %+v", kept)
		}
	})
}

func TestUpgradeCommandsOnLocalInstall(t *testing.T) {
	fakeManagedVM(t)
	if kind := localInstallKind(); kind != installKindMacVM {
		t.Fatalf("kind %q", kind)
	}
	modeReadFile = func(string) ([]byte, error) { return nil, os.ErrNotExist }
	t.Setenv("APP_LOCAL_MODE", "")
	if kind := localInstallKind(); kind != "" {
		t.Fatalf("server kind %q", kind)
	}
}
