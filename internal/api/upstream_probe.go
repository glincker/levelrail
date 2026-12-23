package api

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/docker"
	"github.com/glincker/levelrail/internal/reconcile/application"
	"github.com/glincker/levelrail/internal/store"
)

const (
	envUpstreamProbeTimeout     = "APP_UPSTREAM_PROBE_TIMEOUT"
	defaultUpstreamProbeTimeout = 3 * time.Second
)

// upstreamProbe says which protocol the app's own port speaks.
type upstreamProbe struct {
	Checked     bool `json:"checked"`
	SpeaksHTTPS bool `json:"speaks_https"`
	// CertTrusted is true when the certificate verifies for ServerName.
	CertTrusted bool   `json:"cert_trusted"`
	ServerName  string `json:"server_name,omitempty"`
}

// probeUpstreamTLS does one verified handshake with dial; verification is never skipped.
func probeUpstreamTLS(ctx context.Context, dial, serverName string) upstreamProbe {
	out := upstreamProbe{ServerName: serverName}
	d := tls.Dialer{Config: &tls.Config{ServerName: serverName, MinVersion: tls.VersionTLS12}}
	conn, err := d.DialContext(ctx, "tcp", dial)
	if err == nil {
		_ = conn.Close()
		out.Checked, out.SpeaksHTTPS, out.CertTrusted = true, true, true
		return out
	}
	var certErr *tls.CertificateVerificationError
	var recordErr tls.RecordHeaderError
	switch {
	case errors.As(err, &certErr):
		out.Checked, out.SpeaksHTTPS = true, true
	case errors.As(err, &recordErr):
		out.Checked = true
	}
	return out
}

// probeAppUpstream probes only the loopback port this app's own container publishes, on this node.
func (rt *Router) probeAppUpstream(ctx context.Context, svc *store.DesiredService) *upstreamProbe {
	out := &upstreamProbe{}
	if rt.execRuntime == nil || svc.NodeID != "" {
		return out
	}
	runtime, err := rt.execRuntime("")
	if err != nil {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, envDurationOr(envUpstreamProbeTimeout, defaultUpstreamProbeTimeout))
	defer cancel()
	state, err := runtime.InspectByName(ctx, application.ContainerName(svc.Name, application.NameImage(*svc), svc.RestartNonce))
	if err != nil || state == nil || !state.Running {
		return out
	}
	port, ok := docker.PrimaryPort(state.Ports, svc.Port)
	if !ok {
		return out
	}
	res := probeUpstreamTLS(ctx, net.JoinHostPort("127.0.0.1", strconv.Itoa(port.HostPort)), rt.upstreamServerName(ctx, svc))
	return &res
}

func (rt *Router) upstreamServerName(ctx context.Context, svc *store.DesiredService) string {
	for _, d := range svc.Domains {
		if !strings.HasPrefix(d, "*.") {
			return d
		}
	}
	host, _ := rt.autoHost(ctx, svc.Name)
	return host
}
