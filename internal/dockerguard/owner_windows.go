//go:build windows

package dockerguard

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows"
)

// privateDir creates dir and replaces its DACL with a protected one for SYSTEM,
// Administrators and this process's user: the Windows form of 0700, since
// Windows reports every directory as 0777 and os.Chmod sets no ACL (ADR 093).
func privateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("dockerguard: create socket dir: %w", err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("dockerguard: read the process user: %w", err)
	}
	sd, err := windows.SecurityDescriptorFromString(fmt.Sprintf("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;%s)", user.User.Sid.String()))
	if err != nil {
		return fmt.Errorf("dockerguard: build socket dir ACL: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("dockerguard: read socket dir ACL: %w", err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, info, nil, nil, dacl, nil); err != nil {
		return fmt.Errorf("dockerguard: protect socket dir %s so only this user can reach the guard: %w", dir, err)
	}
	return nil
}
