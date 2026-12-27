package main

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

const healthcheckTimeout = 3 * time.Second

// Used as a Docker HEALTHCHECK on the distroless image, which has no shell, curl, or wget.
func runHealthcheck(ctx context.Context, out io.Writer, ready bool) error {
	ctx, cancel := context.WithTimeout(ctx, healthcheckTimeout)
	defer cancel()

	listen := healthcheckListenAddr(ctx)
	addr := dashboardDialAddr(listen)
	if addr == "" {
		return fmt.Errorf("no dialable address for %q", listen)
	}

	path := "/api/v1/brand"
	if ready {
		path = "/readyz"
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+path, nil) // NOSONAR: addr is always loopback, this process checking its own local HTTP listener, never a real network HTTPS gap
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second}).Do(req)
	if err != nil {
		return fmt.Errorf("request %s: %w", addr, err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("unhealthy: %s returned %d", addr, resp.StatusCode)
	}
	_, _ = fmt.Fprintln(out, "ok")
	return nil
}

// healthcheckAgentsFlag makes healthcheck test the agent listener instead of the dashboard.
const healthcheckAgentsFlag = "--agents"

// dialAgentListener reports whether something accepts connections on the agent address.
func dialAgentListener(ctx context.Context, listen string) error {
	addr := dashboardDialAddr(listen)
	if addr == "" {
		return fmt.Errorf("no dialable agent address for %q", listen)
	}
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", addr)
	if err != nil {
		return fmt.Errorf("agent listener: %w", err)
	}
	return conn.Close()
}

// A shell run has no APP_HTTP_ADDR, so fall back to the service unit's value before the default.
func healthcheckListenAddr(ctx context.Context) string {
	if exe, err := os.Executable(); err == nil {
		return serviceHTTPAddr(ctx, filepath.Base(exe))
	}
	return httpAddr()
}
