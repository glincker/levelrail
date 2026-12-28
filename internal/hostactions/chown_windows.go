package hostactions

import (
	"io/fs"
	"os"
)

// keepOwner does nothing: Windows hosts have no unix ownership to keep.
func keepOwner(*os.File, fs.FileInfo) error { return nil }

// ref: a3530f98ed2a
