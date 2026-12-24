//go:build windows

package main

import (
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/glincker/levelrail/internal/localmode"
)

func TestDevResetPasswordFileIsOwnerOnly(t *testing.T) {
	dir := devInstanceDir(t)
	stubControlPlane(t, func([]string, []string) ([]byte, []byte, error) {
		return []byte("generated password: s\n"), nil, nil
	})
	if code, output := runResetPassword(t, dir); code != exitOK {
		t.Fatalf("code=%d output=%q", code, output)
	}
	sd, err := windows.GetNamedSecurityInfo(localmode.AdminFilePath(dir), windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	if acl := sd.String(); !strings.HasPrefix(acl, "D:P") || strings.Contains(acl, ";;;BU)") || strings.Contains(acl, ";;;WD)") {
		t.Errorf("admin file DACL = %s", acl)
	}
}
