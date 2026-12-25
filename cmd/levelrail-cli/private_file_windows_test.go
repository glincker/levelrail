//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows"
)

func TestSecretFileHasAPrivateACL(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.key")
	for _, content := range []string{"a longer first key", "k"} {
		if err := writeSecretFile(path, []byte(content)); err != nil {
			t.Fatal(err)
		}
		if got, err := os.ReadFile(path); err != nil || string(got) != content { //nolint:gosec // test temp file
			t.Fatalf("content = %q, %v; want %q", got, err, content)
		}
		sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
		if err != nil {
			t.Fatal(err)
		}
		control, _, err := sd.Control()
		if err != nil {
			t.Fatal(err)
		}
		dacl, _, err := sd.DACL()
		if err != nil {
			t.Fatal(err)
		}
		// SYSTEM, Administrators and this user, with nothing inherited.
		if control&windows.SE_DACL_PROTECTED == 0 || dacl.AceCount != 3 {
			t.Fatalf("control %#x, %d entries: %s", control, dacl.AceCount, sd)
		}
	}
}
