//go:build windows

package fsacl

import (
	"fmt"

	"golang.org/x/sys/windows"
)

// Protect replaces path's DACL with full control for SYSTEM, Administrators
// and the user this process runs as, and nobody else. The DACL is protected,
// so nothing is inherited from the parent folder (ProgramData grants Users
// read by default). Directories pass the grants on to files created inside.
func Protect(path string) error {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("fsacl: read process user: %w", err)
	}
	sddl := "D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.User.Sid.String() + ")"
	sd, err := windows.SecurityDescriptorFromString(sddl)
	if err != nil {
		return fmt.Errorf("fsacl: build security descriptor: %w", err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		return fmt.Errorf("fsacl: read DACL: %w", err)
	}
	info := windows.SECURITY_INFORMATION(windows.DACL_SECURITY_INFORMATION | windows.PROTECTED_DACL_SECURITY_INFORMATION)
	if err := windows.SetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, info, nil, nil, dacl, nil); err != nil {
		return fmt.Errorf("fsacl: set DACL on %s: %w", path, err)
	}
	return nil
}

// CheckOwner refuses a path owned by anyone but SYSTEM, Administrators or
// this process's user: an owner can rewrite the DACL, so a folder another
// user created first under ProgramData must not hold the agent's identity.
func CheckOwner(path string) error {
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		return fmt.Errorf("fsacl: read owner of %s: %w", path, err)
	}
	owner, _, err := sd.Owner()
	if err != nil {
		return fmt.Errorf("fsacl: read owner of %s: %w", path, err)
	}
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return fmt.Errorf("fsacl: read process user: %w", err)
	}
	if owner.IsWellKnown(windows.WinLocalSystemSid) || owner.IsWellKnown(windows.WinBuiltinAdministratorsSid) || owner.Equals(user.User.Sid) {
		return nil
	}
	return fmt.Errorf("fsacl: %s is owned by %s, not SYSTEM, Administrators or this user; remove it and retry", path, owner)
}
