//go:build linux

package localmode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func ownsLoopbackPort(_ context.Context, st State, port int) (bool, error) {
	raw, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		return false, err
	}
	fdDir := filepath.Join("/proc", fmt.Sprint(st.ChildPID), "fd")
	entries, err := os.ReadDir(fdDir)
	if err != nil {
		return false, err
	}
	var held []string
	for _, e := range entries {
		if target, err := os.Readlink(filepath.Join(fdDir, e.Name())); err == nil {
			held = append(held, target)
		}
	}
	loopback := fmt.Sprintf("0100007F:%04X", port)
	wildcard := fmt.Sprintf("00000000:%04X", port)
	exact := false
	for _, line := range strings.Split(string(raw), "\n") {
		f := strings.Fields(line)
		// Field 3 is the state (0A is listening), field 9 the socket inode.
		if len(f) < 10 || f[3] != "0A" || (f[1] != loopback && f[1] != wildcard) {
			continue
		}
		if !slices.Contains(held, "socket:["+f[9]+"]") {
			return false, nil
		}
		exact = exact || f[1] == loopback
	}
	return exact, nil
}
