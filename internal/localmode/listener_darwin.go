//go:build darwin

package localmode

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"strings"
)

func ownsLoopbackPort(ctx context.Context, st State, port int) (bool, error) {
	child := strconv.Itoa(st.ChildPID)
	return loopbackHeldBy(ctx, port, func(pid, _ string) bool { return pid == child })
}

func userHoldsLoopbackPort(ctx context.Context, port int) (bool, error) {
	self := strconv.Itoa(os.Getuid())
	return loopbackHeldBy(ctx, port, func(_, uid string) bool { return uid == self })
}

func loopbackHeldBy(ctx context.Context, port int, owns func(pid, uid string) bool) (bool, error) {
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-iTCP:"+strconv.Itoa(port), "-sTCP:LISTEN", "-F", "pun").Output() //nolint:gosec // fixed binary, numeric port
	if err != nil {
		return false, err
	}
	return lsofLoopbackHeldBy(string(out), port, owns), nil
}

// lsofLoopbackHeldBy needs every listener that can answer on 127.0.0.1:port to pass owns.
func lsofLoopbackHeldBy(out string, port int, owns func(pid, uid string) bool) bool {
	p := strconv.Itoa(port)
	pid, uid, exact := "", "", false
	for _, line := range strings.Split(out, "\n") {
		switch {
		case strings.HasPrefix(line, "p"):
			pid, uid = line[1:], ""
		case strings.HasPrefix(line, "u"):
			uid = line[1:]
		case line == "n127.0.0.1:"+p, line == "n*:"+p:
			if !owns(pid, uid) {
				return false
			}
			exact = exact || line == "n127.0.0.1:"+p
		}
	}
	return exact
}
