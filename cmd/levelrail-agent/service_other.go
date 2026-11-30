//go:build !windows

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
)

func defaultIdentityPath() string { return defaultIdentityFile }

func prepareStateDir() error { return nil }

// runServiceCommand keeps the usage the same everywhere; Linux and macOS
// hosts run the agent under systemd or launchd instead.
func runServiceCommand(_ []string, _, stderr io.Writer) int {
	_, _ = fmt.Fprintln(stderr, "levelrail-agent service is Windows only; on Linux run the agent under systemd")
	return 2
}

func runAsServiceIfNeeded(func(context.Context, *slog.Logger) error) (bool, int) { return false, 0 }
