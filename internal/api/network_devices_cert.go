package api

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strings"
	"syscall"
	"time"

	"github.com/glincker/levelrail/internal/alerting"
	"github.com/glincker/levelrail/internal/store"
)

// The certificate is untrusted text, so what is kept of it is bounded.
const maxNetworkDeviceCertName = 200

const (
	deviceCertExpired  = "expired"
	deviceCertExpiring = "expiring_soon"
)

var errNoDeviceTLS = errors.New("api: device serves no TLS")

// networkDeviceCertStatus is empty when there is no certificate or its end is not close.
func (rt *Router) networkDeviceCertStatus(d store.NetworkDevice, now time.Time) string {
	// ref: 1aee85b2b412
	end, err := time.Parse(time.RFC3339, d.CertExpiresAt)
	if err != nil {
		return ""
	}
	switch status := alerting.CertExpiryStatus(end, now, rt.certWarningWindow()); status {
	case deviceCertExpired, deviceCertExpiring:
		return status
	}
	return ""
}

func (rt *Router) networkDeviceView(d store.NetworkDevice) networkDevice {
	out := toNetworkDevice(d)
	out.CertStatus = rt.networkDeviceCertStatus(d, time.Now())
	return out
}

// networkDeviceTLSTarget picks the named port, else an https admin URL, else 443.
func networkDeviceTLSTarget(d store.NetworkDevice) (host, port string) {
	if h, p, err := net.SplitHostPort(d.Address); err == nil {
		return h, p
	}
	if u, err := url.Parse(d.AdminURL); err == nil && u.Scheme == "https" && u.Hostname() != "" {
		if p := u.Port(); p != "" {
			return u.Hostname(), p
		}
		return u.Hostname(), "443"
	}
	return strings.Trim(d.Address, "[]"), "443"
}

// peekNetworkDeviceCert returns errNoDeviceTLS when the port is closed or speaks no TLS,
// and any other error when the answer is unknown.
func peekNetworkDeviceCert(ctx context.Context, dial func(context.Context, string, string) (net.Conn, error), host, port string) (*x509.Certificate, error) {
	raw, err := dial(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) {
			return nil, errNoDeviceTLS
		}
		return nil, err
	}
	cfg := selfSignedDeviceTLS()
	if _, err := netip.ParseAddr(host); err != nil {
		cfg.ServerName = host
	}
	conn := tls.Client(raw, cfg)
	defer func() { _ = conn.Close() }()
	if err := conn.HandshakeContext(ctx); err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return nil, errNoDeviceTLS
	}
	certs := conn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		return nil, errNoDeviceTLS
	}
	return certs[0], nil
}

func deviceCertName(names ...string) string {
	for _, n := range names {
		if n = strings.TrimSpace(n); n != "" {
			if len(n) > maxNetworkDeviceCertName {
				n = strings.ToValidUTF8(n[:maxNetworkDeviceCertName], "")
			}
			return n
		}
	}
	return ""
}

// recordNetworkDeviceCert keeps the last known certificate when the peek could not tell.
func (rt *Router) recordNetworkDeviceCert(ctx context.Context, d store.NetworkDevice, timeout time.Duration) store.NetworkDevice {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	host, port := networkDeviceTLSTarget(d)
	cert, err := peekNetworkDeviceCert(ctx, rt.networkDeviceDialer(timeout), host, port)
	switch {
	case errors.Is(err, errNoDeviceTLS):
		d.CertExpiresAt, d.CertSubject, d.CertIssuer, d.CertFingerprint = "", "", "", ""
	case err == nil:
		sum := sha256.Sum256(cert.Raw)
		d.CertExpiresAt = cert.NotAfter.UTC().Format(time.RFC3339)
		d.CertSubject = deviceCertName(append([]string{cert.Subject.CommonName}, cert.DNSNames...)...)
		d.CertIssuer = deviceCertName(append([]string{cert.Issuer.CommonName}, cert.Issuer.Organization...)...)
		d.CertFingerprint = hex.EncodeToString(sum[:])
	}
	return d
}
