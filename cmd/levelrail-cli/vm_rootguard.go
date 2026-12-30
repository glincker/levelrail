package main

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"slices"
)

// rootReadOnly are the commands that change nothing, so sudo does them no harm.
var rootReadOnly = []string{"status", "logs", "top", "os-updates status", "autostart status", "share list", "egress list", "open", "help", "-h", "--help"}

var (
	geteuid   = os.Geteuid
	guardGOOS = runtime.GOOS
)

// rootGuard refuses a change made with sudo, or one that root owned files would block. It only advises.
func rootGuard(w io.Writer, prog, group string, args []string, dataDir string) bool {
	// ref: 6df613df3d27
	if guardGOOS != "darwin" || len(args) == 0 || slices.Contains(rootReadOnly, args[0]) ||
		(len(args) > 1 && slices.Contains(rootReadOnly, args[0]+" "+args[1])) {
		return false
	}
	if geteuid() == 0 {
		_, _ = fmt.Fprintf(w, "%s %s: run this without sudo; files made as root block every later command\n", prog, group)
		return true
	}
	if uid, ok := ownerUID(dataDir); ok && uid == 0 {
		abs, err := filepath.Abs(dataDir)
		if err != nil {
			abs = dataDir
		}
		_, _ = fmt.Fprintf(w, "%s %s: %s belongs to root, from an earlier run with sudo. Run: sudo chown -R \"$(id -un)\" %s\n", prog, group, abs, shellQuote(abs))
		return true
	}
	return false
}
