package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"slices"
	"syscall"

	"github.com/glincker/levelrail/internal/ingress"
	"github.com/glincker/levelrail/internal/localmode"
	"github.com/glincker/levelrail/internal/store"
)

// applyLocalMode enforces the loopback-only rules of a local instance and serves its apps over plain HTTP.
func applyLocalMode(ctx context.Context, logger *slog.Logger, db *store.DB) error {
	if !localmode.Enabled(os.Getenv) {
		return nil
	}
	for _, addr := range []string{httpAddr(), ingressHTTPAddr(), ingressHTTPSAddr(), agentAddr()} {
		if err := localmode.ValidateListenAddr(addr); err != nil {
			return fmt.Errorf("local mode: %w", err)
		}
	}
	if os.Getenv("APP_PUBLIC_HOST") == "" {
		if err := os.Setenv("APP_PUBLIC_HOST", ingress.LocalHost); err != nil {
			return fmt.Errorf("local mode: set public host: %w", err)
		}
	}
	settings, err := db.GetIngressSettings(ctx)
	if err != nil {
		return fmt.Errorf("local mode: read ingress settings: %w", err)
	}
	if !settings.TLSTerminatedUpstream {
		gates, err := db.ListDomainKeyGates(ctx)
		if err != nil {
			return fmt.Errorf("local mode: list key gates: %w", err)
		}
		// Startup goes on, so the dashboard stays available to turn the gate off.
		if slices.ContainsFunc(gates, func(g store.DomainKeyGate) bool { return g.Enabled }) {
			logger.Warn("local mode: plain http not enabled while a domain requires API keys", slog.String("code", "key_gate_enabled"))
		} else {
			settings.TLSTerminatedUpstream = true
			if err := db.UpdateIngressSettings(ctx, settings); err != nil {
				return fmt.Errorf("local mode: serve apps over plain http: %w", err)
			}
		}
	}
	if localmode.Relayed(os.Getenv) {
		if err := localmode.ServeRelay(ctx, os.Getenv(localmode.EnvRelayDir), map[string]string{
			localmode.RoleDashboard: httpAddr(), localmode.RoleHTTP: ingressHTTPAddr(), localmode.RoleHTTPS: ingressHTTPSAddr(),
		}); err != nil {
			return fmt.Errorf("local mode: %w", err)
		}
	}
	logger.Info("local mode: loopback only, apps are served at <app>.localhost over plain http")
	return nil
}

// localRelayCommand runs the port publisher of a containerized local instance.
const localRelayCommand = "local-relay"

// runLocalRelay needs neither the data directory nor the engine socket, so its container gets neither.
func runLocalRelay() error {
	if !localmode.Relayed(os.Getenv) {
		return errors.New(localmode.EnvRelayDir + " is not set")
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	return localmode.PublishRelay(ctx, os.Getenv(localmode.EnvRelayDir))
}
