package apiclient

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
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
	// RootTrusted is set when the root given to ProbeCertificate signed it for this host.
	RootTrusted bool
	NotAfter    time.Time
}

// ProbeCertificate reads the certificate at rawURL and says whether this computer trusts it.
// It sends nothing but the handshake. root is the TLSRoot a profile saved, or empty.
func ProbeCertificate(ctx context.Context, rawURL, root string) (*ServerCertificate, error) {
	// ref: e93fe4720b31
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
	opts := x509.VerifyOptions{DNSName: u.Hostname(), Intermediates: intermediates}
	_, verr := leaf.Verify(opts)
	out := &ServerCertificate{Fingerprint: tlspin.CertFingerprint(leaf), PublicTrusted: verr == nil, NotAfter: leaf.NotAfter.UTC()}
	if root != "" {
		opts.Roots = tlsRootPool(root)
		_, rerr := leaf.Verify(opts)
		out.RootTrusted = rerr == nil
	}
	return out, nil
}

// PinInternalRoot returns creds trusting the server's own CA root instead of one certificate, which
// the CA renews within hours. The root is read over the connection creds already pin, and is only
// taken when it signed what the server presents.
func PinInternalRoot(ctx context.Context, creds Credentials) (Credentials, error) {
	ca, err := NewClient(creds.APIURL, creds.Token).GetInternalCA(ctx)
	if err != nil {
		return creds, err
	}
	block, _ := pem.Decode([]byte(ca.PEM))
	if block == nil {
		return creds, errors.New("the server sent no root certificate")
	}
	root := base64.StdEncoding.EncodeToString(block.Bytes)
	cert, err := ProbeCertificate(ctx, creds.APIURL, root)
	if err != nil {
		return creds, err
	}
	if !cert.RootTrusted {
		return creds, errors.New("the certificate was not signed by the server's own CA")
	}
	creds.TLSFingerprint, creds.TLSRoot = "", root
	setTLSPin(creds.APIURL, tlsPin{root: root, confirmed: true})
	return creds, nil
}
