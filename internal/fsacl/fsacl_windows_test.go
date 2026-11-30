//go:build windows

package fsacl

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"
)

func TestProtectDirAndInheritance(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "state")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := Protect(dir); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "identity.json")
	if err := os.WriteFile(file, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, file} {
		sd, err := windows.GetNamedSecurityInfo(p, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		acl := sd.String()
		for _, want := range []string{";;;SY)", ";;;BA)", user.User.Sid.String()} {
			if !strings.Contains(acl, want) {
				t.Errorf("%s DACL %s lacks %s", p, acl, want)
			}
		}
		for _, open := range []string{";;;WD)", ";;;BU)", ";;;AU)"} {
			if strings.Contains(acl, open) {
				t.Errorf("%s DACL grants %s: %s", p, open, acl)
			}
		}
	}
	sd, _ := windows.GetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if !strings.HasPrefix(sd.String(), "D:P") {
		t.Errorf("dir DACL is not protected from inheritance: %s", sd)
	}
}

func TestProtectFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mesh.key")
	if err := os.WriteFile(file, []byte("k"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Protect(file); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(file, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if acl := sd.String(); !strings.HasPrefix(acl, "D:P") || strings.Contains(acl, ";;;BU)") {
		t.Errorf("file DACL = %s", acl)
	}
	if _, err := os.ReadFile(file); err != nil { //nolint:gosec // test temp file
		t.Errorf("owner can no longer read the file: %v", err)
	}
}

func TestCheckOwnerAcceptsOwnFolder(t *testing.T) {
	if err := CheckOwner(t.TempDir()); err != nil {
		t.Fatalf("CheckOwner on a folder this user created: %v", err)
	}
	if err := CheckOwner(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("CheckOwner accepted a missing path")
	}
}
