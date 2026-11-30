//go:build windows

package dockerguard

import (
	"context"
	"net"
	"strings"

	"github.com/Microsoft/go-winio"
)

const pipePrefix = `\\.\pipe\`

// dialUpstream connects to the daemon: a named pipe on Windows (ADR 093), or a unix socket when one is configured.
func dialUpstream(ctx context.Context, upstream string) (net.Conn, error) {
	if strings.HasPrefix(upstream, pipePrefix) {
		return winio.DialPipeContext(ctx, upstream)
	}
	var d net.Dialer
	return d.DialContext(ctx, "unix", upstream)
}

// upstreamPipe turns npipe:////./pipe/NAME, the Docker host form, into the \\.\pipe\NAME path the dialer takes.
func upstreamPipe(host string) (string, bool) {
	rest, ok := strings.CutPrefix(host, "npipe://")
	if !ok {
		return "", false
	}
	name, ok := strings.CutPrefix(strings.ReplaceAll(rest, `\`, "/"), "//./pipe/")
	if !ok || name == "" || strings.Contains(name, "/") {
		return "", false
	}
	return pipePrefix + name, true
}
