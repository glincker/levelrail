//go:build windows

package fsacl

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func isPrivate(t *testing.T, path string) bool {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	return control&windows.SE_DACL_PROTECTED != 0
}

func TestProtectLocalLeavesNetworkSharesAlone(t *testing.T) {
	file := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	vol := filepath.VolumeName(file)
	// The administrative share of this machine reaches the same file over SMB.
	share := `\\localhost\` + vol[:1] + "$" + file[len(vol):]
	if _, err := os.Stat(share); err != nil {
		t.Logf("no administrative share here: %v", err)
	} else if err := ProtectLocal(share); err != nil {
		t.Errorf("a share must not fail: %v", err)
	} else if isPrivate(t, file) {
		t.Error("the ACL of a file on a share was replaced")
	}
	for _, p := range []string{file, filepath.Dir(file)} {
		if err := ProtectLocal(p); err != nil {
			t.Fatal(err)
		}
		if !isPrivate(t, p) {
			t.Errorf("%s: a local path must get the private ACL", p)
		}
	}
}
