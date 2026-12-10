package core

import (
	"os"
	"path/filepath"
	"runtime"
)

// BundledName is the engine file name looked up next to the server executable.
const BundledName = "levelrail-core"

// BundledPath returns the engine file next to the given executable, or "" when it is not there.
// Absent means the built-in engine runs and nothing is logged.
func BundledPath(exe string) string {
	// ref: 3c1f6a9d27be
	if exe == "" {
		return ""
	}
	name := BundledName
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	p := filepath.Join(filepath.Dir(exe), name)
	if info, err := os.Stat(p); err != nil || !info.Mode().IsRegular() {
		return ""
	}
	return p
}
