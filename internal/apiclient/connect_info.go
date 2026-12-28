package apiclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/glincker/levelrail/internal/tlspin"
)

const certProbeTimeout = 10 * time.Second

// ServerCertificate is what a server presented, before any token is sent to it.
type ServerCertificate struct {
	Fingerprint   string
	PublicTrusted bool
	NotAfter      time.Time
}

// ProbeCertificate reads the certificate at rawURL and says whether this computer trusts it.
// It sends nothing but the handshake.
func ProbeCertificate(ctx context.Context, rawURL string) (*ServerCertificate, error) {
	// ref: e93fe4720b31
	return probeCertificate(ctx, rawURL, nil)
}

func probeCertificate(ctx context.Context, rawURL string, roots *x509.CertPool) (*ServerCertificate, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Hostname() == "" {
		return nil, fmt.Errorf("%q is not an https URL", rawURL)
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	ctx, cancel := context.WithTimeout(ctx, certProbeTimeout)
	defer cancel()
	d := &tls.Dialer{Config: &tls.Config{ServerName: u.Hostname(), MinVersion: tls.VersionTLS12, InsecureSkipVerify: true}} //nolint:gosec // reads the certificate only, verified below
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return nil, fmt.Errorf("reach %s: %w", u.Host, err)
	}
	defer func() { _ = conn.Close() }()
	tc, ok := conn.(*tls.Conn)
	if !ok || len(tc.ConnectionState().PeerCertificates) == 0 {
		return nil, fmt.Errorf("%s presented no certificate", u.Host)
	}
	chain := tc.ConnectionState().PeerCertificates
	leaf := chain[0]
	intermediates := x509.NewCertPool()
	for _, c := range chain[1:] {
		intermediates.AddCert(c)
	}
	_, verr := leaf.Verify(x509.VerifyOptions{DNSName: u.Hostname(), Roots: roots, Intermediates: intermediates})
	return &ServerCertificate{Fingerprint: tlspin.CertFingerprint(leaf), PublicTrusted: verr == nil, NotAfter: leaf.NotAfter.UTC()}, nil
}
