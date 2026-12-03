package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/vmruntime"
)

// A browser tries [::1] first for *.localhost, so who holds it decides who gets the page,
// the setup code and the password.
type v6State int

const (
	v6Unheld  v6State = iota // nothing listens, browsers fall back to 127.0.0.1
	v6Forward                // the VM's own ssh forward holds it
	v6Foreign                // another program, or one that cannot be identified
)

const (
	lsofPath      = "/usr/sbin/lsof"
	forwardHolder = "ssh"
	dialWait      = time.Second
	// The forwards can come up a moment after the dashboard answers on 127.0.0.1.
	vmForwardTries = 5
)

// loopbackAnswers reports whether something accepts on addr. Only a clear refusal counts as free.
func loopbackAnswers(ctx context.Context, network, addr string) bool {
	// ref: bb654f39e9f5
	d := net.Dialer{Timeout: dialWait}
	c, err := d.DialContext(ctx, network, addr)
	if err == nil {
		_ = c.Close()
		return true
	}
	// A host without IPv6 loopback cannot have a listener there either.
	return !errors.Is(err, syscall.ECONNREFUSED) && !errors.Is(err, syscall.EADDRNOTAVAIL) &&
		!errors.Is(err, syscall.EAFNOSUPPORT) && !errors.Is(err, syscall.ENETUNREACH)
}

func hostV6State(ctx context.Context, port int) v6State {
	p := strconv.Itoa(port)
	if !loopbackAnswers(ctx, "tcp6", net.JoinHostPort("::1", p)) {
		return v6Unheld
	}
	// lsof only lists this user's sockets without root, so another user's listener reads as foreign.
	out, err := exec.CommandContext(ctx, lsofPath, "-nP", "-a", "-iTCP:"+p, "-sTCP:LISTEN", "-F", "pcn").Output() //nolint:gosec // fixed binary, numeric port
	if err == nil && heldByForward(string(out), port) {
		return v6Forward
	}
	return v6Foreign
}

// heldByForward reads `lsof -F pcn`: exactly one process may listen on [::1]:port, it must be ssh,
// and the same process must hold 127.0.0.1:port, as Lima's one ssh master does.
func heldByForward(out string, port int) bool {
	p := strconv.Itoa(port)
	v4, v6 := "127.0.0.1:"+p, "[::1]:"+p
	var pid string
	names := map[string][]string{}
	cmds := map[string]string{}
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid = line[1:]
		case 'c':
			cmds[pid] = line[1:]
		case 'n':
			names[pid] = append(names[pid], line[1:])
		}
	}
	var holders []string
	for id, n := range names {
		if slices.Contains(n, v6) {
			holders = append(holders, id)
		}
	}
	return len(holders) == 1 && cmds[holders[0]] == forwardHolder && slices.Contains(names[holders[0]], v4)
}

// vmPortFree needs both loopback families: a bind alone can succeed beside a wildcard listener.
func vmPortFree(port int) bool {
	ctx := context.Background()
	p := strconv.Itoa(port)
	if !localmode.LoopbackFree(port) || loopbackAnswers(ctx, "tcp4", net.JoinHostPort("127.0.0.1", p)) {
		return false
	}
	if loopbackAnswers(ctx, "tcp6", net.JoinHostPort("::1", p)) {
		return false
	}
	ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp6", net.JoinHostPort("::1", p))
	if err != nil {
		return !errors.Is(err, syscall.EADDRINUSE) && !errors.Is(err, syscall.EACCES)
	}
	_ = ln.Close()
	return true
}

// loopbackBlock says why a link to this port must not be shown or opened, or "" when it may.
// A running VM must hold [::1] itself; before a boot nobody may hold it.
func (e *vmEnv) loopbackBlock(ctx context.Context, port int, running bool) string {
	switch st := e.v6(ctx, port); {
	case running && st == v6Forward, !running && st == v6Unheld:
		return ""
	case st == v6Unheld:
		return fmt.Sprintf("the VM is not holding [::1]:%d, which a browser tries first, so another program could take it. Run `"+cliProg+" vm stop` and `"+cliProg+" vm start`", port)
	}
	return fmt.Sprintf("another program on this Mac is listening on [::1]:%d, where a browser would send the page, setup code and password. Quit it, or run `"+cliProg+" vm stop` and `"+cliProg+" vm start` to move to a free port", port)
}

func (e *vmEnv) waitForward(ctx context.Context, port int) {
	for i := 1; i < vmForwardTries && ctx.Err() == nil && e.v6(ctx, port) == v6Unheld; i++ {
		e.sleep(vmPollInterval)
	}
}

// guardStatus withholds the address while [::1] is not safe, and lists what the VM holds.
func (e *vmEnv) guardStatus(ctx context.Context, r *vmStatusReport, s vmruntime.Settings, running bool) {
	if why := e.loopbackBlock(ctx, s.DashboardPort, running); why != "" {
		r.DashboardURL, r.DashboardBlocked = "", why
	}
	if !running {
		return
	}
	notes := map[v6State]string{v6Unheld: "not held, restart the VM", v6Forward: "held by the VM", v6Foreign: "held by ANOTHER PROGRAM"}
	for _, p := range []int{s.DashboardPort, s.IngressPort} {
		r.Forwards = append(r.Forwards, fmt.Sprintf("[::1]:%d (%s)", p, notes[e.v6(ctx, p)]))
	}
}

func (r vmStatusReport) dashboardLine() string {
	if r.Operation != "" {
		return "not ready yet (" + r.Operation + " in progress)"
	}
	if r.DashboardBlocked != "" {
		return "withheld: " + r.DashboardBlocked
	}
	return r.DashboardURL
}
