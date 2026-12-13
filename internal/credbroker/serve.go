package credbroker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"time"

	"github.com/glincker/levelrail/kit/netguard"
)

const defaultListen = "127.0.0.1:18400"

// Run serves the broker until ctx ends. Routes come from EnvRoutes (no secrets), values from files.
func Run(ctx context.Context, logger *slog.Logger, lookup func(string) (string, bool)) error {
	// ref: 419055dfcf6c
	get := func(k string) string {
		v, _ := lookup(k)
		return strings.TrimSpace(v)
	}
	var routes []Route
	if err := json.Unmarshal([]byte(get(EnvRoutes)), &routes); err != nil || len(routes) == 0 {
		return fmt.Errorf("%s must be a non-empty JSON list", EnvRoutes)
	}
	dir := get(EnvSecretDir)
	if dir == "" {
		return fmt.Errorf("%s is required", EnvSecretDir)
	}
	listen := get(EnvListen)
	if listen == "" {
		listen = defaultListen
	}
	// The guarded client refuses internal addresses at dial time, so a DNS answer cannot redirect a credential inward.
	h, err := New(routes, dir, netguard.NewClient().Transport, logger)
	if err != nil {
		return err
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", listen)
	if err != nil {
		return fmt.Errorf("listen: %w", err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 10 * time.Second}
	errc := make(chan error, 1)
	go func() { errc <- srv.Serve(ln) }()
	logger.Info("credential broker started", slog.String("listen", listen), slog.Int("routes", len(routes)))
	var serveErr error
	select {
	case <-ctx.Done():
	case serveErr = <-errc:
	}
	shut, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(shut)
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		return serveErr
	}
	return nil
}
