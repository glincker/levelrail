//go:build linux

package localmode

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

func ownsLoopbackPort(_ context.Context, st State, port int) (bool, error) {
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
	return loopbackHeldBy(port, func(_, inode string) bool { return slices.Contains(held, "socket:["+inode+"]") })
}

func userHoldsLoopbackPort(_ context.Context, port int) (bool, error) {
	self := strconv.Itoa(os.Getuid())
	return loopbackHeldBy(port, func(uid, _ string) bool { return uid == self })
}

func loopbackHeldBy(port int, owns func(uid, inode string) bool) (bool, error) {
	raw, err := os.ReadFile("/proc/net/tcp")
	if err != nil {
		return false, err
	}
	return procLoopbackHeldBy(string(raw), port, owns), nil
}

// procLoopbackHeldBy needs every listener that can answer on 127.0.0.1:port to pass owns.
func procLoopbackHeldBy(table string, port int, owns func(uid, inode string) bool) bool {
	loopback := fmt.Sprintf("0100007F:%04X", port)
	wildcard := fmt.Sprintf("00000000:%04X", port)
	exact := false
	for _, line := range strings.Split(table, "\n") {
		f := strings.Fields(line)
		// Field 3 is the state (0A is listening), field 7 the user id, field 9 the socket inode.
		if len(f) < 10 || f[3] != "0A" || (f[1] != loopback && f[1] != wildcard) {
			continue
		}
		if !owns(f[7], f[9]) {
			return false
		}
		exact = exact || f[1] == loopback
	}
	return exact
}
