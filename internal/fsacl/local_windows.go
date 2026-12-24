//go:build windows

package fsacl

import (
	"fmt"
	"strings"

	"golang.org/x/sys/windows"
)

// ProtectLocal is Protect for a path the user chose, which may be on a network share or a FAT
// drive. Those are left alone: a server may not know this machine's accounts, so the private
// DACL could lock the user out, and FAT has no DACL to set.
func ProtectLocal(path string) error {
	ours, err := hasLocalACL(path)
	if err != nil {
		return err
	}
	if !ours {
		return nil
	}
	return Protect(path)
}

func hasLocalACL(path string) (bool, error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return false, fmt.Errorf("fsacl: %s: %w", path, err)
	}
	// Backup semantics are needed to open a directory.
	h, err := windows.CreateFile(p, windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE,
		nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
	if err != nil {
		return false, fmt.Errorf("fsacl: open %s: %w", path, err)
	}
	defer func() { _ = windows.CloseHandle(h) }()
	if isRemote(h) {
		return false, nil
	}
	var flags uint32
	if err := windows.GetVolumeInformationByHandle(h, nil, 0, nil, nil, &flags, nil, 0); err != nil {
		return false, fmt.Errorf("fsacl: read the volume of %s: %w", path, err)
	}
	return flags&windows.FILE_PERSISTENT_ACLS != 0, nil
}

// isRemote reads the resolved path, so a mapped drive or a link to a share counts as remote.
func isRemote(h windows.Handle) bool {
	buf := make([]uint16, windows.MAX_LONG_PATH)
	n, err := windows.GetFinalPathNameByHandle(h, &buf[0], uint32(len(buf)), 0) //nolint:gosec // fixed small size
	if err != nil || int(n) > len(buf) {
		return false
	}
	return strings.HasPrefix(windows.UTF16ToString(buf[:n]), `\\?\UNC\`)
}
