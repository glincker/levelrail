//go:build !windows

package dockerguard

import (
	"context"
	"net"
)

// dialUpstream connects to the daemon socket the guard forwards to.
func dialUpstream(ctx context.Context, upstream string) (net.Conn, error) {
	var d net.Dialer
	return d.DialContext(ctx, "unix", upstream)
}

// upstreamPipe is Windows only; elsewhere an npipe:// host cannot be guarded.
func upstreamPipe(string) (string, bool) { return "", false }
