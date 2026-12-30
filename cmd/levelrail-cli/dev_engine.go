package main

import (
	"context"
	"fmt"
	"strings"

	"github.com/glincker/levelrail/internal/localmode"
)

// engineSizeWarning is one line for a small engine, or "" when it is big enough or gives no answer.
func engineSizeWarning(ctx context.Context, sock string, lookupEnv func(string) (string, bool)) string {
	// ref: 641851a6eb27
	if !strings.HasPrefix(engineHost(sock), "unix://") {
		return ""
	}
	size, err := localmode.ReadEngineSize(ctx, sock)
	if err != nil {
		return ""
	}
	return localmode.SizeWarning(size, localmode.EngineKind(sock), lookupEnv)
}

// waitForEngine reports true when the engine went away and came back, so the server can start again.
func (s *devSupervisor) waitForEngine(ctx context.Context) bool {
	// Only an engine that answered at the start is one that can have gone away.
	if !s.engineAnswered || localmode.PingEngine(ctx, s.sock) == nil {
		return false
	}
	w, err := localmode.EngineWaitFromEnv(s.lookupEnv)
	if err != nil {
		_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
		return false
	}
	_, _ = fmt.Fprintln(s.stdout, "the container engine stopped answering, waiting for the engine...")
	err = w.Wait(ctx, func(ctx context.Context) error {
		if takeStopRequest(s.opts.dataDir) {
			s.halt()
		}
		return localmode.PingEngine(ctx, s.sock)
	})
	if err != nil {
		if ctx.Err() == nil {
			_, _ = fmt.Fprintf(s.stderr, "%s dev: %v\n", s.prog, err)
		}
		return false
	}
	_, _ = fmt.Fprintln(s.stdout, "the engine is back, starting again")
	return true
}
