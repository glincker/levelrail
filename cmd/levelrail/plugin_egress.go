package main

import (
	"context"
	"log/slog"
	"os"

	"github.com/glincker/levelrail/internal/plugin/egressproxy"
)

// runPluginEgressSignals keeps the plugin-egress word working for sidecars that
// run the server image; cmd/levelrail-egress is the same program on its own.
func runPluginEgressSignals(logger *slog.Logger) error {
	return egressproxy.Main(context.Background(), logger, os.Args[2:], os.Stdin, os.Stdout, os.LookupEnv)
}
