package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/docker"
)

const (
	bootDockerCallTimeout = 10 * time.Second
	eventRetryFloor       = time.Second
	eventRetryMax         = 30 * time.Second
	// eventBufferSize lets a burst queue while a pass runs so the engine can coalesce it.
	eventBufferSize = 64
)

// resilientEventSource gives stream consumers that stop on close a stream that reconnects instead.
type resilientEventSource struct {
	src    alerting.EventSource
	logger *slog.Logger
}

// Events implements alerting.EventSource; errors are logged here, so the error channel stays nil.
func (s resilientEventSource) Events(ctx context.Context) (<-chan docker.Event, <-chan error) {
	return resilientEvents(ctx, s.src.Events, s.logger), nil
}

// resilientEvents re-subscribes to the Docker event stream with backoff, so
// the reconciler recovers when the daemon restarts or was down at boot.
func resilientEvents(ctx context.Context, subscribe func(context.Context) (<-chan docker.Event, <-chan error), logger *slog.Logger) <-chan docker.Event {
	out := make(chan docker.Event, eventBufferSize)
	go func() {
		defer close(out)
		wait := eventRetryFloor
		for ctx.Err() == nil {
			events, errs := subscribe(ctx)
			start := time.Now()
			for ev := range events {
				select {
				case out <- ev:
				case <-ctx.Done():
					return
				}
			}
			if err, ok := <-errs; ok && err != nil {
				logger.Error("docker event stream error", slog.String("error", err.Error()))
			}
			if ctx.Err() != nil {
				return
			}
			if time.Since(start) > eventRetryMax {
				wait = eventRetryFloor
			}
			logger.Warn("docker event stream ended, resubscribing", slog.Duration("in", wait))
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			wait = min(wait*2, eventRetryMax)
		}
	}()
	return out
}
