// Package shareaccess says why a shared folder looks empty or unreadable.
package shareaccess

import (
	"context"
	"errors"
	"io/fs"
)

// Outcome is what listing the folder on both sides showed.
type Outcome string

// Outcomes.
const (
	OK         Outcome = "ok"
	MacRefused Outcome = "mac_refused"
	VMRefused  Outcome = "vm_refused"
	// VMEmpty means the Mac sees files and the VM sees none.
	VMEmpty Outcome = "vm_empty"
)

// Counter returns how many entries a folder holds.
type Counter func(ctx context.Context, path string) (int, error)

// Check lists the folder from the Mac and from the VM. Other errors are returned as they are.
func Check(ctx context.Context, mac, vm Counter, hostPath, guestPath string) (Outcome, error) {
	// ref: 933883f64459
	n, err := mac(ctx, hostPath)
	if errors.Is(err, fs.ErrPermission) {
		return MacRefused, nil
	}
	if err != nil {
		return "", err
	}
	m, err := vm(ctx, guestPath)
	switch {
	case errors.Is(err, fs.ErrPermission):
		return VMRefused, nil
	case err != nil:
		return "", err
	case n > 0 && m == 0:
		return VMEmpty, nil
	}
	return OK, nil
}

// Advice is the next step for o. program is what macOS lists in the setting.
func Advice(o Outcome, program string) string {
	if o == OK {
		return ""
	}
	return "macOS did not allow the folder to be read. Open System Settings, Privacy and Security, Files and Folders, " +
		"turn the folder on for " + program + ", then restart the VM. A start at login may not be able to ask, " +
		"so start it once by hand."
}
