//go:build windows

package main

import (
	"context"
	"log/slog"
	"time"
)

// lockAgentCA is a no-op: the control plane runs on Linux and macOS, this only keeps the build whole.
func lockAgentCA(context.Context, *slog.Logger, string, time.Duration) (func(), error) {
	// ref: e7d2ebc9410b
	return func() {}, nil
}
