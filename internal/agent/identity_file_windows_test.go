//go:build windows

package agent

import (
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

// The identity holds the node's private key: on Windows that must be enforced
// by a protected DACL, and a staged renewal must not die on the directory fsync.
func TestIdentityFileWindowsDACL(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Levelrail", "agent")
	f := NewIdentityFile(filepath.Join(dir, "identity.json"))
	if err := f.CheckWritable(); err != nil {
		t.Fatal(err)
	}
	if err := f.Save(testIdentity("a")); err != nil {
		t.Fatalf("Save() error = %v", err)
	}
	if err := f.Stage(testIdentity("b")); err != nil {
		t.Fatalf("Stage() error = %v", err)
	}
	for _, p := range []string{dir, f.Path, f.PrevPath()} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		acl := sd.String()
		if !strings.Contains(acl, ";;;SY)") || !strings.Contains(acl, ";;;BA)") {
			t.Errorf("%s DACL = %s, want SYSTEM and Administrators", p, acl)
		}
		for _, open := range []string{";;;WD)", ";;;BU)", ";;;AU)"} {
			if strings.Contains(acl, open) {
				t.Errorf("%s DACL grants %s: %s", p, open, acl)
			}
		}
	}
}
