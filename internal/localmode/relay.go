package localmode

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

// EnvRelayDir is the directory of the unix sockets that join a containerized local instance to its port publisher.
const EnvRelayDir = "APP_LOCAL_RELAY_DIR"

// Ports the publisher listens on inside its own container.
const (
	RelayDashboardPort = 8080
	RelayHTTPPort      = 8081
	RelayHTTPSPort     = 8443
)

const (
	relayDialTimeout = 10 * time.Second
	relayAcceptPause = 50 * time.Millisecond
)

// Relayed reports whether this local instance is reached through a port publisher container.
func Relayed(getenv func(string) string) bool { return strings.TrimSpace(getenv(EnvRelayDir)) != "" }

func relaySocket(dir, role string) string { return filepath.Join(dir, role+".sock") }

// ServeRelay opens one unix socket per role in dir and forwards each to its loopback address until ctx ends.
func ServeRelay(ctx context.Context, dir string, targets map[string]string) error {
	// ref: 1fcbaddc2d16
	for role, addr := range targets {
		path := relaySocket(dir, role)
		// A killed instance leaves its socket file behind.
		if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("localmode: clear relay socket: %w", err)
		}
		ln, err := (&net.ListenConfig{}).Listen(ctx, "unix", path)
		if err != nil {
			return fmt.Errorf("localmode: relay socket: %w", err)
		}
		// The publisher runs as another, unprivileged user; only the two containers mount this directory.
		if err := os.Chmod(path, 0o666); err != nil { //nolint:gosec // see above
			_ = ln.Close()
			return fmt.Errorf("localmode: open relay socket to the publisher: %w", err)
		}
		go relayConns(ctx, ln, "tcp", addr)
	}
	return nil
}

// PublishRelay is the publisher side: it forwards its container's ports to the sockets in dir until ctx ends.
func PublishRelay(ctx context.Context, dir string) error {
	for role, port := range map[string]int{RoleDashboard: RelayDashboardPort, RoleHTTP: RelayHTTPPort, RoleHTTPS: RelayHTTPSPort} {
		ln, err := (&net.ListenConfig{}).Listen(ctx, "tcp", ":"+strconv.Itoa(port))
		if err != nil {
			return fmt.Errorf("localmode: relay port %d: %w", port, err)
		}
		go relayConns(ctx, ln, "unix", relaySocket(dir, role))
	}
	<-ctx.Done()
	return nil
}

func relayConns(ctx context.Context, ln net.Listener, network, addr string) {
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() })
	defer stop()
	for {
		c, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				return
			}
			time.Sleep(relayAcceptPause)
			continue
		}
		go relayConn(ctx, c, network, addr)
	}
}

func relayConn(ctx context.Context, c net.Conn, network, addr string) {
	defer func() { _ = c.Close() }()
	up, err := (&net.Dialer{Timeout: relayDialTimeout}).DialContext(ctx, network, addr)
	if err != nil {
		return
	}
	defer func() { _ = up.Close() }()
	stop := context.AfterFunc(ctx, func() { _, _ = c.Close(), up.Close() })
	defer stop()
	var wg sync.WaitGroup
	wg.Go(func() { relayCopy(up, c) })
	wg.Go(func() { relayCopy(c, up) })
	wg.Wait()
}

// relayCopy passes the end of one direction on, so the other can still finish its response.
func relayCopy(dst, src net.Conn) {
	_, _ = io.Copy(dst, src)
	if half, ok := dst.(interface{ CloseWrite() error }); ok {
		_ = half.CloseWrite()
	}
}
