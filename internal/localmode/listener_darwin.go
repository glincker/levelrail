//go:build darwin

package localmode

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
)

func ownsLoopbackPort(ctx context.Context, st State, port int) (bool, error) {
	p := strconv.Itoa(port)
	out, err := exec.CommandContext(ctx, "/usr/sbin/lsof", "-nP", "-a", "-iTCP:"+p, "-sTCP:LISTEN", "-F", "pn").Output() //nolint:gosec // fixed binary, numeric port
	if err != nil {
		return false, err
	}
	pid, exact := "", false
	for _, line := range strings.Split(string(out), "\n") {
		if strings.HasPrefix(line, "p") {
			pid = line[1:]
			continue
		}
		if line != "n127.0.0.1:"+p && line != "n*:"+p {
			continue
		}
		if pid != strconv.Itoa(st.ChildPID) {
			return false, nil
		}
		exact = exact || line == "n127.0.0.1:"+p
	}
	return exact, nil
}
