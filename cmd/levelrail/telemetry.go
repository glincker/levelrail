package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/glincker/levelrail/internal/demo"
	"github.com/glincker/levelrail/internal/installping"
	"github.com/glincker/levelrail/internal/runtimesettings"
	"github.com/glincker/levelrail/internal/store"
	"github.com/glincker/levelrail/internal/version"
)

func installPingConfig(rs *runtimesettings.Service) func(context.Context) installping.Config {
	// ref: 5ec6bafeaeb3
	return func(ctx context.Context) installping.Config {
		return installping.Config{
			Enabled:  rs.Bool(ctx, runtimesettings.KeyInstallPing),
			Endpoint: rs.String(ctx, runtimesettings.KeyInstallPingURL),
		}
	}
}

// runTelemetry is `telemetry status|show|off`, run on the host against the data directory.
func runTelemetry(ctx context.Context, args []string, dataDir string, stdout io.Writer, openStore func(context.Context) (*store.DB, error)) error {
	usage := errors.New("usage: telemetry status|show|off")
	if len(args) != 1 {
		return usage
	}
	switch args[0] {
	case "off":
		if err := installping.OptOut(dataDir); err != nil {
			return fmt.Errorf("turn telemetry off: %w", err)
		}
		_, err := fmt.Fprintln(stdout, "Anonymous install ping is off on this host.")
		return err
	case "show":
		p, err := installping.Build(dataDir, installping.EventHeartbeat, version.Version, demo.InContainer)
		if err != nil {
			return fmt.Errorf("build payload (run as the server user, or with sudo): %w", err)
		}
		return json.NewEncoder(stdout).Encode(p)
	case "status":
		db, err := openStore(ctx)
		if err != nil {
			return fmt.Errorf("open store: %w", err)
		}
		defer func() { _ = db.Close() }()
		cfg := installPingConfig(runtimesettings.New(db, os.LookupEnv))(ctx)
		state := "on"
		if reason := installping.Blocked(cfg, dataDir, version.Version, os.Getenv); reason != "" {
			state = "nothing is sent: " + reason
		}
		endpoint := cfg.Endpoint
		if endpoint == "" {
			endpoint = "(empty)"
		}
		_, err = fmt.Fprintf(stdout, "Anonymous install ping: %s\nEndpoint: %s\n", state, endpoint)
		return err
	}
	return usage
}
