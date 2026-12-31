package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"slices"
	"strconv"
	"time"

	"github.com/glincker/levelrail/internal/vmruntime"
	"github.com/glincker/levelrail/internal/vmruntime/egresstest"
)

const (
	envEgressTestTimeout = "APP_VM_EGRESS_TEST_TIMEOUT"
	defEgressTestTimeout = 5 * time.Second
)

var egressOutcomes = map[egresstest.Outcome]string{
	egresstest.NameNotFound:   "this Mac cannot find that name",
	egresstest.MacCannotReach: "this Mac cannot reach it either, so the problem is outside the VM",
	egresstest.OnlyVMCannot:   "this Mac can reach it and the VM cannot",
	egresstest.BothCan:        "reachable from this Mac and from the VM",
}

func (e *vmEnv) egressTest(ctx context.Context, raw string, jsonOut bool, stdout io.Writer, lookupEnv vmruntime.Lookup) error {
	// ref: da5d52ca23e5
	h, err := vmruntime.ParsePrivateHost(raw)
	if err != nil {
		return err
	}
	s, err := e.load()
	if err != nil {
		return err
	}
	if err := e.requireRunning(ctx); err != nil {
		return err
	}
	var dialer net.Dialer
	res, err := egresstest.Prober{
		Allowed: func(string, int) bool {
			return slices.ContainsFunc(s.PrivateHosts, func(p vmruntime.PrivateHost) bool { return p.String() == h.String() })
		},
		Lookup: func(ctx context.Context, host string) ([]string, error) {
			addrs, err := e.resolve(ctx, host)
			out := make([]string, 0, len(addrs))
			for _, a := range addrs {
				out = append(out, a.String())
			}
			return out, err
		},
		MacDial: func(ctx context.Context, addr string) error {
			conn, err := dialer.DialContext(ctx, "tcp", addr)
			if err != nil {
				return err
			}
			return conn.Close()
		},
		// A guest command that fails means no connection.
		VMDial: func(ctx context.Context, argv []string) (bool, error) {
			_, err := e.runner.Run(ctx, append([]string{"shell", vmInstance, "--"}, argv...)...)
			if errors.Is(ctx.Err(), context.Canceled) {
				return false, ctx.Err()
			}
			return err == nil, nil
		},
		Timeout: durationEnv(lookupEnv, envEgressTestTimeout, defEgressTestTimeout),
	}.Test(ctx, h.Host, int(h.Port))
	if errors.Is(err, egresstest.ErrNotListed) {
		return fmt.Errorf("%w: `%s vm egress add %s`", err, cliProg, net.JoinHostPort(h.Host, strconv.Itoa(int(h.Port))))
	}
	if err != nil {
		return err
	}
	if jsonOut {
		return json.NewEncoder(stdout).Encode(res)
	}
	_, _ = fmt.Fprintf(stdout, "%s: %s\n", h, egressOutcomes[res.Outcome])
	return nil
}
