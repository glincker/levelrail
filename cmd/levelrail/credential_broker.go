package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/glincker/levelrail/internal/credbroker"
)

// runCredentialBroker serves one app's credential broker until SIGTERM or interrupt.
func runCredentialBroker(logger *slog.Logger) error {
	// ref: e1021bc46343
	// "credential-broker ingest <dir>" is the exec'd helper that receives secrets on stdin.
	if len(os.Args) > 3 && os.Args[2] == "ingest" {
		return credbroker.Ingest(os.Stdin, os.Args[3])
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return credbroker.Run(ctx, logger, os.LookupEnv)
}
