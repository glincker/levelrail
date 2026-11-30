//go:build windows

package fsacl

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/windows"
)

// privateSD grants full control to SYSTEM, Administrators and the user this
// process runs as, and nobody else. P stops inheritance from the parent
// (ProgramData grants Users read and create); OICI passes it to children.
func privateSD() (*windows.SECURITY_DESCRIPTOR, error) {
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return nil, fmt.Errorf("fsacl: read process user: %w", err)
	}
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)(A;OICI;FA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return nil, fmt.Errorf("fsacl: build security descriptor: %w", err)
	}
	return sd, nil
}

// Protect replaces path's DACL with the private one.
func Protect(path string) error {
	sd, err := privateSD()
	if err != nil {
		return err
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

// MkdirPrivate makes dir a private folder. A new one is created with the
// private DACL already set, so no other user can drop a file into it first.
// An existing one must be a real folder (not a junction or link) owned by
// SYSTEM, Administrators or this user, and then gets the private DACL.
func MkdirPrivate(dir string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		sd, err := privateSD()
		if err != nil {
			return err
		}
		p, err := windows.UTF16PtrFromString(dir)
		if err != nil {
			return fmt.Errorf("fsacl: %s: %w", dir, err)
		}
		sa := &windows.SecurityAttributes{SecurityDescriptor: sd}
		sa.Length = uint32(unsafe.Sizeof(*sa))
		if err := windows.CreateDirectory(p, sa); err != nil && !errors.Is(err, windows.ERROR_ALREADY_EXISTS) {
			return fmt.Errorf("fsacl: create %s: %w", dir, err)
		}
		info, err = os.Lstat(dir)
		if err != nil {
			return fmt.Errorf("fsacl: %s: %w", dir, err)
		}
	} else if err != nil {
		return fmt.Errorf("fsacl: %s: %w", dir, err)
	}
	if !info.IsDir() || info.Mode()&(os.ModeSymlink|os.ModeIrregular) != 0 || isReparsePoint(info) {
		return fmt.Errorf("fsacl: %s is not a plain folder (a link or junction); remove it and retry", dir)
	}
	if err := CheckOwner(dir); err != nil {
		return err
	}
	return Protect(dir)
}

func isReparsePoint(info os.FileInfo) bool {
	d, ok := info.Sys().(*windows.Win32FileAttributeData)
	return ok && d.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// SingleLink refuses an open file that has other hard links or is a
// reparse point, so a planted link cannot redirect a privileged write.
func SingleLink(f *os.File) error {
	var fi windows.ByHandleFileInformation
	if err := windows.GetFileInformationByHandle(windows.Handle(f.Fd()), &fi); err != nil {
		return fmt.Errorf("fsacl: inspect %s: %w", f.Name(), err)
	}
	if fi.NumberOfLinks != 1 || fi.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		return fmt.Errorf("fsacl: %s has %d links or is a reparse point; remove it and retry", f.Name(), fi.NumberOfLinks)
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
