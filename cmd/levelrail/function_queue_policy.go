package main

import (
	"context"

	"github.com/glincker/levelrail/internal/functions"
	"github.com/glincker/levelrail/internal/runtimesettings"
)

func functionQueuePolicy(s *runtimesettings.Service) func(context.Context) functions.QueuePolicy {
	// ref: f22d0fa93581
	return func(ctx context.Context) functions.QueuePolicy {
		return functions.QueuePolicy{
			PerFunction:        s.Int(ctx, runtimesettings.KeyFunctionQueuePerFunction),
			HeldMax:            s.Int(ctx, runtimesettings.KeyFunctionQueueHeldMax),
			HoldMaxAge:         s.Duration(ctx, runtimesettings.KeyFunctionQueueHoldMaxAge),
			PauseAfterTimeouts: s.Int(ctx, runtimesettings.KeyFunctionQueuePauseTimeouts),
			ProbeInterval:      s.Duration(ctx, runtimesettings.KeyFunctionQueueProbeInterval),
			AttentionAfter:     s.Duration(ctx, runtimesettings.KeyFunctionQueueAttentionAfter),
		}
	}
}
