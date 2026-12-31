// Package egresstest says which side blocks a private host: the name, the Mac or only the VM.
package egresstest

import (
	"context"
	"errors"
	"net"
	"strconv"
	"time"
)

// Outcome is where a connection to the host stops.
type Outcome string

// Outcomes.
const (
	NameNotFound   Outcome = "name_not_found"
	MacCannotReach Outcome = "mac_cannot_reach"
	OnlyVMCannot   Outcome = "only_vm_cannot"
	BothCan        Outcome = "both_can"
)

// ErrNotListed means the host is not on the egress list, so it is not tried.
var ErrNotListed = errors.New("the host is not on the egress list, add it first")

// Prober holds the two sides. It only connects and closes, and opens nothing.
type Prober struct {
	Allowed func(host string, port int) bool
	Lookup  func(ctx context.Context, host string) ([]string, error)
	MacDial func(ctx context.Context, addr string) error
	// VMDial reports whether the VM reached the host. An error means the check could not run.
	VMDial  func(ctx context.Context, argv []string) (bool, error)
	Timeout time.Duration
}

// Result is one test.
type Result struct {
	Host    string  `json:"host"`
	Port    int     `json:"port"`
	Outcome Outcome `json:"outcome"`
}

// VMCommand is the guest command for one TCP connection. Host and port are arguments, never script.
func VMCommand(host string, port int, timeout time.Duration) []string {
	// ref: 5ffa5e4519f0
	secs := max(1, int(timeout.Seconds()))
	return []string{"timeout", strconv.Itoa(secs), "bash", "-c", `exec 3<>"/dev/tcp/$1/$2"`, "bash", host, strconv.Itoa(port)}
}

// Test looks the name up, then tries from the Mac and from the VM, each under Timeout.
func (p Prober) Test(ctx context.Context, host string, port int) (Result, error) {
	res := Result{Host: host, Port: port}
	if !p.Allowed(host, port) {
		return res, ErrNotListed
	}
	within := func() (context.Context, context.CancelFunc) { return context.WithTimeout(ctx, p.Timeout) }
	lctx, cancel := within()
	addrs, err := p.Lookup(lctx, host)
	cancel()
	if err != nil || len(addrs) == 0 {
		res.Outcome = NameNotFound
		return res, ctx.Err()
	}
	mctx, cancel := within()
	err = p.MacDial(mctx, net.JoinHostPort(host, strconv.Itoa(port)))
	cancel()
	if err != nil {
		res.Outcome = MacCannotReach
		return res, ctx.Err()
	}
	vctx, cancel := within()
	defer cancel()
	ok, err := p.VMDial(vctx, VMCommand(host, port, p.Timeout))
	switch {
	case errors.Is(vctx.Err(), context.DeadlineExceeded) && ctx.Err() == nil:
		res.Outcome = OnlyVMCannot
	case err != nil:
		return res, err
	case ok:
		res.Outcome = BothCan
	default:
		res.Outcome = OnlyVMCannot
	}
	return res, nil
}
