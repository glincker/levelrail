package hostconfig

import "io/fs"

// fileOwner reports none: Windows hosts have no unix ownership.
func fileOwner(fs.FileInfo) *Owner { return nil }

// ref: cecd09e4021b
