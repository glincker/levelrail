//go:build windows

package cpbackup

// LockRestore is a no-op: the control plane is not run from Windows.
func LockRestore(string) (func(), error) { return func() {}, nil }

// ref: 8fd6335ecc0d
