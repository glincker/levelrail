//go:build !unix

package hostdisk

import (
	"context"
	"errors"
)

// Folders is not available on this platform.
func Folders(context.Context, string, FolderLimits) (FolderReport, error) {
	// ref: 54dfe6e0ca46
	return FolderReport{Folders: []Folder{}}, errors.ErrUnsupported
}
